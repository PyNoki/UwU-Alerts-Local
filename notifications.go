package main

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

type AlertChannels struct {
	Sound     bool   `json:"sound"`
	Tone      string `json:"tone"`
	Toast     bool   `json:"toast"`
	Dashboard bool   `json:"dashboard"`
}

type NotificationSettings struct {
	Volume   int           `json:"volume"`
	Undercut AlertChannels `json:"undercut"`
	Price    AlertChannels `json:"price"`
}

func defaultNotifications() NotificationSettings {
	preset := AlertChannels{Sound: true, Tone: "bubbles", Dashboard: true}
	return NotificationSettings{Volume: 55, Undercut: preset, Price: preset}
}

func (n NotificationSettings) validate() error {
	if n.Volume < 0 || n.Volume > 100 {
		return errors.New("Use an alert volume from 0 to 100.")
	}
	if !validTone(n.Undercut.Tone) || !validTone(n.Price.Tone) {
		return errors.New("Select a sound from the available choices.")
	}
	return nil
}

func (n NotificationSettings) channels(kind string) AlertChannels {
	if kind == "price" {
		return n.Price
	}
	return n.Undercut
}

type previewRequest struct {
	Tone   string `json:"tone"`
	Volume int    `json:"volume"`
	Toast  bool   `json:"toast"`
}

type desktopBatch struct {
	first Alert
	count int
}

type desktopNotifier struct {
	pending   map[string]desktopBatch // protected by app.mu
	wake      chan struct{}
	output    sync.Mutex
	play      func(string, int) error
	toast     func(string, string) error
	available bool
	issue     string
}

func newDesktopNotifier() desktopNotifier {
	return desktopNotifier{
		pending: map[string]desktopBatch{},
		wake:    make(chan struct{}, 1),
		play:    playTone, toast: showWindowsToast,
	}
}

// Called with app.mu held. Multiple stacks, retainers and items discovered in
// the same market batch should not produce a long sequence of overlapping sounds.
func (a *app) enqueueDesktop(alert Alert) {
	opt := a.prefs.Notifications.channels(alert.Kind)
	if !(opt.Sound && a.prefs.Notifications.Volume > 0) && !opt.Toast {
		return
	}
	d := &a.desktop
	b := d.pending[alert.Kind]
	if b.count == 0 {
		b.first = alert
	}
	b.count++
	d.pending[alert.Kind] = b
	select {
	case d.wake <- struct{}{}:
	default:
	}
}

// Windows sounds play once in the native process, even with a closed browser
// or multiple tabs. Preview never creates an alert or sends a webhook.
func (a *app) outputDesktop(p previewRequest, title, body string, preview bool) error {
	d := &a.desktop
	if p.Volume < 0 || p.Volume > 100 || (p.Tone != "" && !validTone(p.Tone)) {
		return errors.New("Choose a valid sound and volume.")
	}
	if preview {
		if !d.output.TryLock() {
			return errors.New("Let the current sound finish before previewing another.")
		}
	} else {
		d.output.Lock()
	}
	defer d.output.Unlock()
	var toastErr, soundErr error
	if p.Toast {
		if d.available {
			toastErr = d.toast(title, body)
		} else {
			toastErr = errors.New("Start UwU Alerts with its tray icon to use Windows notifications.")
		}
	}
	if p.Tone != "" && p.Volume > 0 {
		soundErr = d.play(p.Tone, p.Volume)
	}
	err := errors.Join(toastErr, soundErr)
	a.mu.Lock()
	defer a.mu.Unlock()
	issue := ""
	if err != nil {
		issue = err.Error()
	}
	if d.issue != issue {
		d.issue = issue
		a.changed()
	}
	return err
}

func (a *app) flushDesktop() {
	a.mu.Lock()
	pending := a.desktop.pending
	a.desktop.pending = map[string]desktopBatch{}
	prefs := a.prefs.Notifications
	a.mu.Unlock()
	for _, kind := range []string{"undercut", "price"} {
		b := pending[kind]
		if b.count == 0 {
			continue
		}
		c := prefs.channels(kind)
		p := previewRequest{Volume: prefs.Volume, Toast: c.Toast}
		if c.Sound {
			p.Tone = c.Tone
		}
		if !p.Toast && (p.Tone == "" || p.Volume == 0) {
			continue
		}
		title, body := b.first.Title, b.first.Body
		if b.count > 1 {
			title = fmt.Sprintf("%d new price alerts", b.count)
			if kind == "undercut" {
				title = fmt.Sprintf("%d new undercuts", b.count)
			}
			body = b.first.Title + " and more. Open Alerts to review them."
		}
		_ = a.outputDesktop(p, title, body, false)
	}
}

func (a *app) desktopWorker(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-a.desktop.wake:
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(180 * time.Millisecond):
		}
		a.flushDesktop()
	}
}
