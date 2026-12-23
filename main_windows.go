package main

import (
	"context"
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/getlantern/systray"
	"golang.org/x/sys/windows"
)

//go:generate go run github.com/akavel/rsrc@v0.10.2 -ico app.ico -arch amd64 -o rsrc_windows_amd64.syso
//go:embed app.ico
var icon []byte

func ptr(s string) *uint16 { p, _ := windows.UTF16PtrFromString(s); return p }
func notifyUser(s string) {
	_, _ = windows.MessageBox(0, ptr(s), ptr("UwU Alerts"), windows.MB_OK|windows.MB_ICONINFORMATION)
}
func openBrowser(address string) {
	if windows.ShellExecute(0, ptr("open"), ptr(address), nil, nil, windows.SW_SHOWNORMAL) != nil {
		notifyUser("Open the dashboard in your browser at " + address)
	}
}

// The lock is released by Windows even if the app terminates unexpectedly.
func reserve(dir string) (*os.File, error) {
	lock, err := os.OpenFile(filepath.Join(dir, "app.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	err = windows.LockFileEx(windows.Handle(lock.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &windows.Overlapped{})
	if err != nil {
		lock.Close()
		return nil, err
	}
	return lock, nil
}

func serve(dir string, headless, noBrowser bool, port int) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	portFile := filepath.Join(dir, "port.txt")
	lock, err := reserve(dir)
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) && !headless {
		if noBrowser {
			return nil
		}
		raw, _ := os.ReadFile(portFile)
		n, err := strconv.Atoi(strings.TrimSpace(string(raw)))
		if err != nil || n < 1 || n > 65535 {
			return errors.New("UwU Alerts is starting. Open it from the system tray in a moment.")
		}
		openBrowser(fmt.Sprintf("http://127.0.0.1:%d/", n))
		return nil
	}
	if err != nil {
		return err
	}
	defer lock.Close()
	endpoint := fmt.Sprintf("127.0.0.1:%d", port)
	ln, err := net.Listen("tcp4", endpoint)
	if err != nil && port == 17458 {
		ln, err = net.Listen("tcp4", "127.0.0.1:0")
	}
	if err != nil {
		return err
	}
	defer ln.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	a, err := openApp(filepath.Join(dir, "alerts.sqlite"), stop)
	if err != nil {
		return fmt.Errorf("Cannot open the local database: %w", err)
	}
	defer a.db.Close()
	if err := os.WriteFile(portFile, []byte(strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)), 0600); err != nil {
		return err
	}
	host := ln.Addr().String()
	address := "http://" + host + "/"
	server := http.Server{Handler: a.handler(host), ReadHeaderTimeout: 4 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 25 * time.Second, IdleTimeout: 45 * time.Second, MaxHeaderBytes: 32768}
	server.BaseContext = func(net.Listener) context.Context { return ctx }
	a.desktop.available = !headless
	var wg sync.WaitGroup
	if a.prefs.Settings.AutoCheck {
		wg.Go(func() { a.check(ctx) })
	}
	wg.Go(func() { a.monitor(ctx) })
	wg.Go(func() { a.notifications(ctx) })
	wg.Go(func() { a.desktopWorker(ctx) })
	var serverErr error
	wg.Go(func() {
		if err := server.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr = err
			stop()
		}
	})
	if headless {
		fmt.Println(address)
		<-ctx.Done()
	} else {
		systray.Run(func() {
			systray.SetIcon(icon)
			systray.SetTooltip("UwU Alerts · Market monitor")
			dashboard := systray.AddMenuItem("Open dashboard", "View watches and alerts")
			systray.AddSeparator()
			quit := systray.AddMenuItem("Quit UwU Alerts", "Stop monitoring")
			if !noBrowser {
				openBrowser(address)
			}
			for {
				select {
				case <-dashboard.ClickedCh:
					openBrowser(address)
				case <-quit.ClickedCh:
					stop()
				case <-ctx.Done():
					systray.Quit()
					return
				}
			}
		}, stop)
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdown); err != nil {
		_ = server.Close()
	}
	wg.Wait()
	return serverErr
}
func main() {
	headless := flag.Bool("headless", false, "run the local server without opening a browser or tray icon")
	noBrowser := flag.Bool("no-browser", false, "start in the system tray without opening the dashboard")
	dir := flag.String("data", "", "override the per-user data directory")
	port := flag.Int("port", 17458, "loopback port, or zero for an available port")
	flag.Parse()
	if *dir == "" {
		base, err := os.UserCacheDir()
		if err != nil {
			notifyUser("Cannot locate your local Windows profile.")
			return
		}
		*dir = filepath.Join(base, "UwU Alerts")
	}
	if err := serve(*dir, *headless, *noBrowser, *port); err != nil {
		if *headless {
			fmt.Fprintln(os.Stderr, err)
		} else {
			notifyUser("Unable to start UwU Alerts.\n\n" + err.Error())
		}
		os.Exit(1)
	}
}
