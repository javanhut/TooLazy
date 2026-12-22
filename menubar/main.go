// Command menubar shows the settings of a running TooLazy in the menu bar, and
// changes them while it runs.
package main

import (
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"fyne.io/systray"
)

// tooLazy is the identity of the installed app.
const tooLazy = "toolazy"

// app connects the menu to TooLazy. Only loop uses it, one thing after another.
type app struct {
	folder  string
	shown   view
	screen  screen
	pairing pairing
	todo    chan func()

	// listed is the server whose models are shown, and when it was asked.
	listed   listing
	listedAt time.Time
}

type listing struct {
	pid int
	server
}

func main() {
	systray.Run(func() {
		if icon, err := os.ReadFile(iconPath()); err == nil {
			systray.SetIcon(icon)
		} else {
			systray.SetTitle("TooLazy") // not started from its app
		}
		systray.SetTooltip("TooLazy settings")
		allowEditing()
		folder, err := supportFolder()
		if err != nil {
			log.Fatal(err)
		}
		todo := make(chan func(), 8)
		go (&app{folder: folder, todo: todo, screen: screen{do: todo}, pairing: pairing{window: codeWindow{}}}).loop()
	}, nil)
}

// iconPath is TooLazy's own icon, which build.sh puts in the app.
func iconPath() string {
	program, _ := os.Executable()
	return filepath.Join(filepath.Dir(program), "..", "Resources", "AppIcon.icns")
}

func (a *app) loop() {
	tick := time.NewTicker(time.Second)
	for {
		a.refresh()
		select {
		case <-tick.C:
		case <-systray.TrayOpenedCh:
			if time.Since(a.listedAt) > 5*time.Second {
				a.listed = listing{} // there may be new ones
			}
		case chosen := <-a.todo:
			chosen()
		}
	}
}

func (a *app) refresh() {
	a.shown.all = running(a.folder)
	a.shown.now = pick(a.shown.all, a.shown.now.PID)
	_, err := os.Stat(a.settingsFile())
	a.shown.kept = err == nil
	a.pairing.check(a.shown.all)
	a.listModels()
	a.screen.show(menu(a.shown, a))
}

// pick stays with the TooLazy being controlled, or else takes the first.
func pick(all []state, pid int) state {
	if index := slices.IndexFunc(all, func(one state) bool { return one.PID == pid }); index >= 0 {
		return all[index]
	}
	if len(all) > 0 {
		return all[0]
	}
	return state{}
}

// listModels has the server's models looked up, unless they have been. It doesn't
// wait, because a server may take its time.
func (a *app) listModels() {
	now := a.shown.now
	wanted := listing{now.PID, serverOf(now.Settings)}
	if now.Mode != modeRun || wanted == a.listed {
		return
	}
	if wanted.BaseURL != a.listed.BaseURL && a.listed.pid != 0 {
		a.shown.models = nil // of another server
	}
	a.listed, a.listedAt = wanted, time.Now()
	go func() {
		got, err := ask(now.socket, request{Models: &wanted.server}, slow)
		if err != nil {
			got.Models = nil
		}
		a.todo <- func() {
			if a.listed == wanted {
				a.shown.models = got.Models
			}
		}
	}()
}

func serverOf(using settings) server { return server{using.Provider, using.BaseURL, using.Local} }

func (a *app) settingsFile() string { return filepath.Join(a.folder, "settings.json") }

// send passes something on to TooLazy, and says so if it refuses.
func (a *app) send(what request) {
	if _, err := ask(a.shown.now.socket, what, slow); err != nil {
		tell("TooLazy didn't do that", err.Error())
	}
}

// MARK: What the person can choose

func (a *app) set(change map[string]any) { a.send(request{Set: change}) }
func (a *app) do(action string)          { a.send(request{Do: action}) }
func (a *app) control(pid int)           { a.shown.now = state{PID: pid} }
func (a *app) quit()                     { systray.Quit() }

// quitTooLazy ends the TooLazy being controlled, and this app too unless there's
// another one to control.
func (a *app) quitTooLazy() {
	if _, err := ask(a.shown.now.socket, request{Do: "quit"}, slow); err != nil {
		tell("TooLazy didn't quit", err.Error())
		return
	}
	if len(a.shown.all) < 2 {
		a.quit()
	}
}

func (a *app) otherModel() {
	if model := askFor("Which model should TooLazy use?", "Use its name as the server knows it. It has to be able to call tools.",
		a.shown.models, a.shown.now.Settings.Model, "Switch"); model != "" {
		a.set(map[string]any{"model": model})
	}
}

// useServer goes on with another server. Nothing changes until the person has chosen
// one of its models.
func (a *app) useServer(provider, address string) {
	now := a.shown.now
	if provider == "claude" && address == claude && now.Key == keyNone && !now.Settings.Local && !a.saveKey() {
		return
	}
	got, err := ask(now.socket, request{Models: &server{provider, address, now.Settings.Local}}, slow)
	if err != nil {
		tell("TooLazy can't use this server", err.Error())
		return
	}
	detail := "Choose one of its models, or type a name. TooLazy sends what it sees and hears there."
	if len(got.Models) == 0 {
		detail = "It didn't list any models. Check that it's running, or type a model's name."
	}
	first := ""
	if len(got.Models) > 0 {
		first = got.Models[0]
	}
	if model := askFor("Which model on "+serverName(provider, address)+"?", detail, got.Models, first, "Switch"); model != "" {
		a.set(map[string]any{"provider": provider, "base_url": address, "model": model})
	}
}

func (a *app) otherServer() {
	address := askFor("Where is the model server?", "Its address, for a server with OpenAI's chat format. Enter only the base URL. Save credentials separately under API Tokens.",
		nil, "http://localhost:8080/v1", "Continue")
	if address != "" {
		a.useServer("openai", address)
	}
}

func (a *app) enterKey() { a.saveKey() }

// saveKey has the person enter a key for Claude, until TooLazy takes one. It's false
// if they'd rather not.
func (a *app) saveKey() bool {
	detail := "Make one at platform.claude.com, under API keys. TooLazy keeps it in your keychain, and only sends it to Anthropic."
	for {
		key := askForSecret("What's your Claude API key?", detail, "Save")
		if key == "" {
			return false
		}
		_, err := ask(a.shown.now.socket, request{Key: &key}, slow)
		if err == nil {
			a.listed = listing{} // it may show other models
			return true
		}
		detail = err.Error()
	}
}

func (a *app) removeKey() {
	if confirm("Remove the saved Claude API key?", "TooLazy then can't use Claude until you enter one again. The key itself stays valid.", "Remove") {
		none := ""
		a.send(request{Key: &none})
	}
}

// remote turns access from phones on or off. Turning it on waits for a click in a
// question from TooLazy itself, so the menu doesn't.
func (a *app) remote(do string) {
	socket := a.shown.now.socket
	go func() {
		if _, err := ask(socket, request{Remote: &remoteChange{Do: do}}, slow); err != nil {
			tell("Remote access", err.Error())
		}
	}()
}

// pairPhone shows a code, once the person clicks Allow in TooLazy's question.
func (a *app) pairPhone() {
	socket := a.shown.now.socket
	go func() {
		got, err := ask(socket, request{Remote: &remoteChange{Do: "pair"}}, slow)
		if err != nil {
			tell("Couldn't pair a phone", err.Error())
			return
		}
		a.todo <- func() {
			if err := a.pairing.show(socket, got.Link); err != nil {
				tell("Couldn't show the code", err.Error())
			}
		}
	}()
}

func (a *app) stopEverything() {
	if err := stopAll(a.shown.all); err != nil {
		tell("Not everything stopped", err.Error()+"\nPress Escape twice, or quit TooLazy.")
	}
}

func (a *app) removePhone(one phone) {
	if confirm("Remove "+one.Name+"?", "It's disconnected at once, and what phones asked for stops. To use it again, pair it again.", "Remove") {
		a.send(request{Remote: &remoteChange{Do: "remove", Phone: one.ID}})
	}
}

func (a *app) addApp() {
	using := a.shown.now.Settings.Apps
	others := slices.DeleteFunc(runningApps(), func(name string) bool { return slices.Contains(using, name) })
	detail := "The AI can then only see and use the apps in this list."
	if name := askFor("Which app may TooLazy use?", detail, others, "", "Add"); name != "" && !slices.Contains(using, name) {
		a.set(map[string]any{"apps": append(slices.Clone(using), name)})
	}
}

func (a *app) openTooLazy() {
	if output, err := exec.Command("/usr/bin/open", "-b", tooLazy).CombinedOutput(); err != nil {
		tell("Couldn't open TooLazy", strings.TrimSpace(string(output))+"\nInstall it with: sh scripts/install.sh")
	}
}

func (a *app) forget() {
	if confirm("Forget TooLazy's saved settings?", "The next time you open it, it starts with its defaults.", "Forget") {
		if err := os.Remove(a.settingsFile()); err != nil {
			tell("Couldn't forget them", err.Error())
		}
	}
}
