//go:build darwin

package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"toolazy/src/internal/control"
	"toolazy/src/internal/notice"
	"toolazy/src/internal/version"
)

const (
	// mainSource is TooLazy as it is on main. It's fixed, and comes over HTTPS.
	mainSource = "https://codeload.github.com/javanhut/TooLazy/tar.gz/refs/heads/main"
	// sourceMax is far more than TooLazy's source.
	sourceMax = 200 << 20
	// restFor is how long TooLazy must have had nothing to do before it restarts.
	restFor = time.Minute
	// restartFile has the settings to go on with after an update.
	restartFile = "restart.json"
	// lastRunFile has the version that was opened last.
	lastRunFile = "last-run"
	updateLog   = "update.log"
)

// updater puts new versions from main in place of the installed app while it runs.
type updater struct {
	folder string // where TooLazy keeps its files
	source string
	// resting is whether nothing would be lost by restarting now.
	resting func() bool
	rest    time.Duration
	// leave gets ready to be restarted.
	leave func(version.Version) error
	// show has the menu say how it's going.
	show func(step updateStep, to version.Version)

	allowed atomic.Bool // the person can turn it off at any time

	mu    sync.Mutex
	tried version.Version
}

type updateStep int

const (
	building updateStep = iota
	waitingToRest
	updateFailed
)

// offer installs a version, unless that was tried already. It doesn't wait.
func (u *updater) offer(latest version.Version) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if !u.allowed.Load() || !u.tried.Before(latest) {
		return
	}
	u.tried = latest
	go func() {
		if err := u.install(latest); err != nil {
			notice.Logf("Couldn't update to %s: %v. More is in %s.", latest, err, filepath.Join(u.folder, updateLog))
			u.show(updateFailed, latest)
		}
	}()
}

// install builds what's on main, and has it take over once TooLazy rests. If all goes
// well that ends this process.
func (u *updater) install(latest version.Version) error {
	u.show(building, latest)
	work, err := os.MkdirTemp("", "toolazy-update-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	source := filepath.Join(work, "source")
	if err := u.download(work, source); err != nil {
		return err
	}
	file, err := os.ReadFile(filepath.Join(source, "version.toml"))
	if err != nil {
		return err
	}
	// It may be newer still by now, but never older.
	got, err := version.Parse(string(file))
	if err != nil {
		return err
	}
	if got.Before(latest) {
		return notice.Errorf("GitHub still gives version %s", got)
	}

	log, err := os.OpenFile(filepath.Join(u.folder, updateLog), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer log.Close()
	script := exec.Command("/bin/sh", filepath.Join(source, "scripts", "update.sh"), work, strconv.Itoa(os.Getpid()))
	script.Stdout, script.Stderr = log, log
	script.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // it goes on after this process
	if err := script.Start(); err != nil {
		return err
	}
	ended := make(chan error, 1)
	go func() { ended <- script.Wait() }()
	cancel := func() {
		syscall.Kill(-script.Process.Pid, syscall.SIGTERM)
		<-ended
	}

	tick := time.NewTicker(min(time.Second, max(u.rest/4, time.Millisecond)))
	defer tick.Stop()
	ready, since := false, time.Now()
	for {
		select {
		case err := <-ended:
			if err == nil {
				err = errors.New("the installer ended early")
			}
			return err
		case <-tick.C:
		}
		if !u.allowed.Load() {
			cancel()
			u.mu.Lock()
			u.tried = version.Version{} // for when it's on again
			u.mu.Unlock()
			return nil
		}
		if !u.resting() {
			since = time.Now()
		}
		if !ready {
			if _, err := os.Stat(filepath.Join(work, "ready")); err != nil {
				continue
			}
			ready = true
			u.show(waitingToRest, got)
		}
		if time.Since(since) < u.rest {
			continue
		}
		if err := u.leave(got); err != nil {
			cancel()
			return err
		}
		if err := os.WriteFile(filepath.Join(work, "go"), nil, 0o600); err != nil {
			cancel()
			return err
		}
		return <-ended // which only comes if this TooLazy wasn't replaced
	}
}

// download unpacks main into a folder.
func (u *updater) download(work, source string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, u.source, nil)
	if err != nil {
		return err
	}
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return notice.Errorf("GitHub answered %s", response.Status)
	}
	packed, err := os.Create(filepath.Join(work, "source.tar.gz"))
	if err != nil {
		return err
	}
	size, err := io.Copy(packed, io.LimitReader(response.Body, sourceMax+1))
	if closed := packed.Close(); err == nil {
		err = closed
	}
	if err != nil {
		return err
	}
	if size > sourceMax {
		return notice.Errorf("the download is too long")
	}
	if err := os.Mkdir(source, 0o700); err != nil {
		return err
	}
	if output, err := exec.CommandContext(ctx, "/usr/bin/tar", "-xzf", packed.Name(), "-C", source, "--strip-components", "1").CombinedOutput(); err != nil {
		return notice.Errorf("couldn't unpack it: %v %s", err, output)
	}
	return nil
}

// goOn is the command for a TooLazy that restarted for an update: the same model and
// settings, without asking, and only listening if it was. It's false if that's not why
// it was opened.
func goOn(folder string, asked command) (command, bool) {
	path := filepath.Join(folder, restartFile)
	info, err := os.Stat(path)
	if err != nil {
		return asked, false
	}
	defer os.Remove(path)
	if since := time.Since(info.ModTime()); since < 0 || since > 10*time.Minute {
		return asked, false
	}
	settings, err := readSettings(path, asked)
	if err != nil {
		notice.Logf("Couldn't go on as before the update: %v.", err)
		return asked, false
	}
	asked = asked.with(settings)
	asked.voice = settings.Microphone
	return asked, true
}

// updated is whether this is the first time a newer TooLazy is opened, and remembers
// that it was.
func updated(folder string, current version.Version) bool {
	path := filepath.Join(folder, lastRunFile)
	file, err := os.ReadFile(path)
	newer := false
	if err == nil {
		last, err := version.Parse(string(file))
		newer = err == nil && last.Before(current)
	} else if _, before := os.Stat(filepath.Join(folder, "updates.json")); before == nil {
		newer = true // versions before this one didn't keep it
	}
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return newer
	}
	if err := os.WriteFile(path, []byte("version = \""+current.String()+"\"\n"), 0o600); err != nil {
		notice.Logf("Couldn't keep which version this is: %v.", err)
	}
	return newer
}

// keepForRestart keeps settings for goOn.
func keepForRestart(folder string, settings control.Settings) error {
	return keepSettings(folder, restartFile, settings)
}
