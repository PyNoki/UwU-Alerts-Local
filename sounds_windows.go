package main

import (
	"encoding/binary"
	"errors"
	"math"
	"runtime"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

type Tone struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Group string `json:"group"`
}

const toneSampleRate = 48000

// Each voice starts with a sine wave. The additional partials have their own
// frequency ratios, relative levels and decay rates, like a plucked string or
// a struck bell. All the sounds are synthesized here without sampled audio.
type partial struct{ ratio, level, decay float64 }
type toneVoice struct {
	attackMS, decay         float64
	partials                []partial
	modHz, vibrato, tremolo float64
}

var (
	mew = toneVoice{attackMS: 15, decay: 1.1, modHz: 21, vibrato: .024, tremolo: .19,
		partials: []partial{{2, .32, 1.5}, {3, .17, 3}, {4, .05, 3}}}
	drop  = toneVoice{attackMS: 6, decay: 3.3, partials: []partial{{2.01, .14, 3}}}
	pluck = toneVoice{attackMS: 6, decay: 3.8, partials: []partial{{2, .38, 3}, {3, .17, 5}, {4, .09, 7}}}
	felt  = toneVoice{attackMS: 12, decay: 2.6, partials: []partial{{1.004, .39, 0}, {2.002, .44, 2}, {3.01, .12, 4}}}
	pad   = toneVoice{attackMS: 54, decay: 1.2, partials: []partial{{1.013, .31, 0}, {2, .18, .9}}}
	pixel = toneVoice{attackMS: 5, decay: 1.4, partials: []partial{{3, .23, 1.2}, {5, .11, 2}, {7, .055, 3}}}
	bell  = toneVoice{attackMS: 7, decay: 2.7, partials: []partial{{2.72, .25, 3}, {4.07, .17, 5}, {5.38, .08, 6}}}
	glass = toneVoice{attackMS: 8, decay: 2.3, partials: []partial{{1.008, .28, .8}, {3.92, .16, 4}}}
	bird  = toneVoice{attackMS: 13, decay: 1.2, modHz: 13, vibrato: .013, partials: []partial{{2, .09, 2}}}
	wood  = toneVoice{attackMS: 4, decay: 5.5, partials: []partial{{2.76, .51, 2}, {5.4, .13, 3}}}
	pure  = toneVoice{attackMS: 11, decay: 2.1}
)

type toneNote struct {
	voice               toneVoice
	startMS, lengthMS   int
	fromHz, toHz, level float64
}

func note(v toneVoice, start, length int, hz, level float64) toneNote {
	return toneNote{v, start, length, hz, hz, level}
}

func slide(v toneVoice, start, length int, from, to, level float64) toneNote {
	return toneNote{v, start, length, from, to, level}
}

type toneScore struct {
	Tone
	notes []toneNote
}

func score(id, name, group string, notes ...toneNote) toneScore {
	return toneScore{Tone{id, name, group}, notes}
}

var toneScores = []toneScore{
	score("bubbles", "Bubble hop", "Playful",
		slide(drop, 0, 172, 480, 930, 1), slide(drop, 105, 185, 690, 1340, .78), slide(drop, 229, 180, 810, 1470, .48)),
	score("kitten", "Kitten chirp", "Playful",
		slide(mew, 0, 290, 455, 865, 1), note(pluck, 194, 256, 1046.5, .43)),
	score("mochi", "Mochi bounce", "Playful",
		slide(mew, 0, 193, 482, 298, .9), slide(pluck, 151, 257, 659, 782, .88)),
	score("hiccup", "Tiny hiccup", "Playful",
		note(wood, 0, 123, 560, .65), slide(mew, 81, 234, 960, 718, 1)),
	score("wink", "Star wink", "Playful",
		note(pluck, 0, 230, 880, .9), note(glass, 70, 349, 1318.5, .57), note(glass, 150, 252, 1760, .28)),

	score("felt", "Felt piano", "Cozy",
		note(felt, 0, 530, 293.66, 1), note(felt, 75, 508, 440, .78), note(felt, 150, 460, 554.37, .72)),
	score("window", "Rainy window", "Cozy",
		note(pad, 0, 593, 329.63, .45), note(drop, 47, 255, 659.26, .63), note(drop, 231, 298, 493.88, .81)),
	score("teacup", "Warm tea", "Cozy",
		note(wood, 0, 143, 390, .75), note(bell, 103, 459, 830.61, .57)),
	score("pillow", "Pillow pluck", "Cozy",
		note(pluck, 0, 358, 392, 1), note(felt, 103, 386, 329.63, .64)),
	score("fireside", "Fireside chord", "Cozy",
		note(pad, 0, 672, 220, 1), note(pad, 15, 643, 329.63, .77), note(felt, 89, 539, 415.3, .56)),

	score("coin", "Pocket coin", "Arcade",
		note(pixel, 0, 90, 783.99, .73), note(pixel, 66, 258, 1174.66, .9)),
	score("steps", "Pixel steps", "Arcade",
		note(pixel, 0, 119, 523.25, .92), note(pixel, 97, 125, 659.26, .86), note(pixel, 196, 199, 880, 1)),
	score("warp", "Warp blip", "Arcade",
		slide(pixel, 0, 250, 978, 293.66, .85), note(drop, 171, 158, 587.33, .67)),
	score("bonus", "Bonus bell", "Arcade",
		note(pixel, 0, 127, 587.33, .78), note(pixel, 91, 124, 880, .73), note(bell, 184, 358, 739.99, .9)),
	score("power", "Soft power-up", "Arcade",
		slide(pixel, 0, 208, 247, 493.88, .89), slide(drop, 127, 293, 493.88, 987.77, .93)),

	score("glass", "Glass chime", "Bells", note(glass, 0, 595, 783.99, 1)),
	score("garden", "Garden bell", "Bells",
		note(bell, 0, 674, 523.25, 1), note(glass, 30, 573, 1046.5, .29)),
	score("silver", "Silver duo", "Bells",
		note(glass, 0, 426, 987.77, .89), note(glass, 139, 503, 739.99, .95)),
	score("wind", "Wind bells", "Bells",
		note(bell, 0, 453, 659.26, .81), note(glass, 98, 472, 987.77, .65), note(bell, 267, 386, 880, .59)),
	score("gong", "Midnight gong", "Bells",
		note(bell, 0, 749, 246.94, 1), note(pad, 0, 686, 251, .47), note(glass, 8, 470, 493.88, .27)),

	score("robin", "Morning bird", "Nature",
		slide(bird, 0, 174, 1210, 1650, .75), slide(bird, 138, 206, 1560, 985, .82), slide(bird, 337, 159, 1170, 1430, .5)),
	score("dew", "Dewdrop", "Nature",
		slide(drop, 0, 324, 573, 1210, 1), slide(drop, 152, 236, 573, 1210, .24)),
	score("cuckoo", "Forest cuckoo", "Nature",
		slide(bird, 0, 244, 836, 774, 1), slide(bird, 255, 304, 667, 615, .92)),
	score("bamboo", "Bamboo tap", "Nature",
		note(wood, 0, 181, 440, .83), note(wood, 134, 225, 293.66, 1)),
	score("cricket", "Cricket song", "Nature",
		slide(bird, 0, 87, 1510, 1600, .7), slide(bird, 72, 90, 1495, 1620, .8),
		slide(bird, 149, 94, 1512, 1620, .7), slide(bird, 258, 127, 1450, 1540, .52)),

	score("ping", "Gentle ping", "Minimal", note(pure, 0, 369, 659.26, 1)),
	score("dots", "Two dots", "Minimal", note(pure, 0, 130, 880, 1), note(pure, 164, 152, 880, .76)),
	score("pulse", "Low pulse", "Minimal", slide(pure, 0, 350, 329.63, 246.94, 1)),
	score("air", "Airy rise", "Minimal", slide(pad, 0, 547, 440, 659.26, 1)),
	score("knock", "Quiet knock", "Minimal", note(wood, 0, 267, 347, 1)),
}

var tones = func() []Tone {
	out := make([]Tone, len(toneScores))
	for i, s := range toneScores {
		out[i] = s.Tone
	}
	return out
}()

func validTone(id string) bool { return lookupTone(id) != nil }

func lookupTone(id string) []toneNote {
	for _, s := range toneScores {
		if s.ID == id {
			return s.notes
		}
	}
	return nil
}

func smoothTone(x float64) float64 {
	x = min(1, x)
	return x * x * (3 - 2*x)
}

func (n toneNote) mix(samples []float64) {
	const perMS = toneSampleRate / 1000
	const turn = 2 * math.Pi
	output := samples[n.startMS*perMS : (n.startMS+n.lengthMS)*perMS]
	v := n.voice
	phase := 0.0
	for i := range output {
		t := float64(i) / toneSampleRate
		x := float64(i) / float64(len(output)-1)
		mod := math.Sin(turn * v.modHz * t)
		pitch := n.fromHz + (n.toHz-n.fromHz)*smoothTone(x*1.45)
		signal := math.Sin(phase)
		for _, p := range v.partials {
			signal += p.level * math.Sin(p.ratio*phase) * math.Exp(-p.decay*x)
		}
		// Smooth each onset and release independently, including overlapping
		// notes. Integrating pitch keeps the oscillators continuous on slides.
		fade := smoothTone(t*1000/v.attackMS) * smoothTone((1-x)*4)
		output[i] += signal * n.level * fade * math.Exp(-v.decay*x) * (1 + v.tremolo*mod)
		phase += turn * pitch * (1 + v.vibrato*mod) / toneSampleRate
	}
}

func toneWave(id string, volume int) ([]byte, error) {
	notes := lookupTone(id)
	if notes == nil {
		return nil, errors.New("Choose a notification sound from the list.")
	}
	if volume < 0 || volume > 100 {
		return nil, errors.New("Choose a volume between 0 and 100.")
	}
	length := 0
	for _, n := range notes {
		length = max(length, n.startMS+n.lengthMS)
	}
	samples := make([]float64, length*toneSampleRate/1000)
	for _, n := range notes {
		n.mix(samples)
	}
	// Match average levels across presets and reserve peak headroom. The
	// user's volume is applied last, entirely within this sound buffer.
	var peak, energy float64
	for _, s := range samples {
		peak = max(peak, math.Abs(s))
		energy += s * s
	}
	rms := math.Sqrt(energy / float64(len(samples)))
	gain := min(.12/rms, .5/peak) * 32767 * float64(volume) / 100

	// RIFF/WAVE, uncompressed signed 16-bit mono PCM.
	wav := make([]byte, 44+2*len(samples))
	le := binary.LittleEndian
	copy(wav, "RIFF")
	le.PutUint32(wav[4:], uint32(len(wav)-8))
	copy(wav[8:], "WAVEfmt ")
	le.PutUint32(wav[16:], 16)
	le.PutUint16(wav[20:], 1)
	le.PutUint16(wav[22:], 1)
	le.PutUint32(wav[24:], toneSampleRate)
	le.PutUint32(wav[28:], toneSampleRate*2)
	le.PutUint16(wav[32:], 2)
	le.PutUint16(wav[34:], 16)
	copy(wav[36:], "data")
	le.PutUint32(wav[40:], uint32(len(wav)-44))
	for i, s := range samples {
		le.PutUint16(wav[44+2*i:], uint16(int16(math.Round(s*gain))))
	}
	return wav, nil
}

var (
	winPlaySound = windows.NewLazySystemDLL("winmm.dll").NewProc("PlaySoundW")
	tonePlayback sync.Mutex
)

func playTone(id string, volume int) error {
	wav, err := toneWave(id, volume)
	if err != nil || volume == 0 {
		return err
	}
	tonePlayback.Lock()
	defer tonePlayback.Unlock()
	if err := winPlaySound.Find(); err != nil {
		return errors.New("Windows sound playback is unavailable.")
	}
	// Synchronous playback keeps the in-memory WAV valid through the entire
	// call. Never substitute the Windows default sound on playback failure.
	const sndSync, sndNoDefault, sndMemory = 0, 0x0002, 0x0004
	ok, _, _ := winPlaySound.Call(uintptr(unsafe.Pointer(&wav[0])), 0, sndSync|sndNoDefault|sndMemory)
	runtime.KeepAlive(wav)
	if ok == 0 {
		return errors.New("Windows could not play the notification sound.")
	}
	return nil
}
