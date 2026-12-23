//go:build windows

package main

import (
	"encoding/binary"
	"math"
	"testing"
)

// Read the actual PCM bytes without loading WinMM or using an audio device.
func tonePCM(t *testing.T, id string, volume int) ([]int, string) {
	t.Helper()
	wav, err := toneWave(id, volume)
	if err != nil {
		t.Fatal(err)
	}
	le := binary.LittleEndian
	if len(wav) <= 44 || len(wav)%2 != 0 || string(wav[:4]) != "RIFF" ||
		int(le.Uint32(wav[4:])) != len(wav)-8 || string(wav[8:16]) != "WAVEfmt " ||
		le.Uint32(wav[16:]) != 16 || le.Uint16(wav[20:]) != 1 || le.Uint16(wav[22:]) != 1 ||
		le.Uint32(wav[24:]) != toneSampleRate || le.Uint32(wav[28:]) != 2*toneSampleRate ||
		le.Uint16(wav[32:]) != 2 || le.Uint16(wav[34:]) != 16 || string(wav[36:40]) != "data" ||
		int(le.Uint32(wav[40:])) != len(wav)-44 {
		t.Fatalf("%s has an invalid WAV header", id)
	}
	samples := make([]int, (len(wav)-44)/2)
	for i := range samples {
		samples[i] = int(int16(le.Uint16(wav[44+2*i:])))
	}
	return samples, string(wav[44:])
}

func TestToneLibrary(t *testing.T) {
	if len(tones) < 25 || tones[0].ID != "bubbles" || tones[0].Name != "Bubble hop" {
		t.Fatalf("missing default or incomplete tone list: %v", tones)
	}
	ids, names, groups, data := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, tone := range tones {
		if tone.ID == "" || tone.Name == "" || tone.Group == "" || ids[tone.ID] || names[tone.Name] || !validTone(tone.ID) {
			t.Fatalf("invalid or duplicate tone %+v", tone)
		}
		ids[tone.ID], names[tone.Name], groups[tone.Group] = true, true, true
		pcm, key := tonePCM(t, tone.ID, 100)
		if data[key] {
			t.Errorf("%s duplicates another waveform", tone.ID)
		}
		data[key] = true
		if len(pcm) < toneSampleRate/5 || len(pcm) > toneSampleRate*4/5 {
			t.Errorf("%s is outside the notification duration range", tone.ID)
		}
		peak, energy := 0, 0.0
		for _, s := range pcm {
			peak = max(peak, s, -s)
			energy += float64(s * s)
		}
		rms := math.Sqrt(energy/float64(len(pcm))) / 32768
		if peak > 16384 || rms < .06 || rms > .125 {
			t.Errorf("%s peak %d, RMS %.3f", tone.ID, peak, rms)
		}
		// A zero crossing alone does not guarantee a soft edge. Check the
		// whole first and last millisecond for abrupt starts and cutoffs.
		if pcm[0] != 0 || pcm[len(pcm)-1] != 0 {
			t.Errorf("%s has a discontinuity", tone.ID)
		}
		for i := range toneSampleRate / 1000 {
			if math.Abs(float64(pcm[i])) > .25*float64(peak) ||
				math.Abs(float64(pcm[len(pcm)-1-i])) > .02*float64(peak) {
				t.Errorf("%s edge did not fade smoothly", tone.ID)
				break
			}
		}
	}
	if len(groups) < 5 {
		t.Errorf("only %d sound families", len(groups))
	}
}

func TestKittenChirp(t *testing.T) {
	full, _ := tonePCM(t, "kitten", 100)
	half, _ := tonePCM(t, "kitten", 50)
	quiet, _ := tonePCM(t, "kitten", 0)
	if len(full) != 450*toneSampleRate/1000 || len(half) != len(full) || len(quiet) != len(full) {
		t.Fatal("unexpected duration")
	}
	for i, s := range full {
		if quiet[i] != 0 || math.Abs(float64(s-2*half[i])) > 1 {
			t.Fatalf("unexpected gain at sample %d", i)
		}
	}
	// Compare rising zero-crossing counts in two 50 ms windows before the
	// second voice enters. The chirrup should glide up in pitch.
	cycles := func(startMS int) int {
		n := 0
		start := startMS * toneSampleRate / 1000
		for i := start; i < start+toneSampleRate/20; i++ {
			if full[i] <= 0 && full[i+1] > 0 {
				n++
			}
		}
		return n
	}
	if low, high := cycles(10), cycles(140); low < 19 || high < low+10 || high > 48 {
		t.Errorf("unexpected pitch glide: %d to %d cycles per 50 ms", low, high)
	}
}

func TestInvalidTone(t *testing.T) {
	for _, tc := range []struct {
		id     string
		volume int
	}{{"", 30}, {"invalid", 0}, {"kitten", -1}, {"kitten", 101}} {
		if data, err := toneWave(tc.id, tc.volume); err == nil || data != nil {
			t.Errorf("accepted invalid sound %+v", tc)
		}
	}
}
