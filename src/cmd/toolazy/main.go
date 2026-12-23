//go:build darwin

// Command toolazy lets any AI see and control this Mac.
package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"toolazy/src/internal/agent"
	"toolazy/src/internal/avatar"
	controlled "toolazy/src/internal/control"
	"toolazy/src/internal/desktop"
	"toolazy/src/internal/keyboard"
	"toolazy/src/internal/mac"
	"toolazy/src/internal/mcp"
	"toolazy/src/internal/notice"
	"toolazy/src/internal/permission"
	"toolazy/src/internal/phrase"
	"toolazy/src/internal/provider"
	"toolazy/src/internal/session"
	"toolazy/src/internal/tool"
	"toolazy/src/internal/version"
	"toolazy/src/internal/voice"
)

const usage = `toolazy: let any AI use this Mac.

  toolazy gestures [--preview]   Point, click and draw with a camera
  toolazy ink                    Draw from JSON on stdin
  toolazy doctor [--request]     Check permissions, and have macOS ask you for them
  toolazy mcp                    Serve MCP over stdio, for AI apps such as Claude and Cursor
  toolazy run [--model M] [TASK] Choose a model and run a task (no TASK: chat)
  toolazy see                    Print what an AI would see right now
  toolazy displays               List the displays, for --display
  toolazy remote [on|off|pair]   Use TooLazy from your phone. More: toolazy remote help
  toolazy version                Print which version this is

Options
  --app NAME         Only see and use this app. Repeat for several.
  --no-images        Never send screenshots, for models without vision
  --grid             The model gives positions on a 0-1000 grid (Gemini, Qwen).
                     On by itself for Qwen 3 models in Ollama
  --display N        Use this display. Default: the main one
  --no-widget        Don't show the sloth. The menu bar item stays

With run
  --direct           Run desktop commands without a chat model
  --model NAME       Use this model instead of opening the model picker
  --provider NAME    openai: any server with OpenAI's chat format, such as Ollama or
                     llama.cpp (default). claude: Anthropic's API, or one like it
  --base-url URL     Model server. Default: http://localhost:11434/v1 (Ollama), or
                     Anthropic's for claude
  --local            Refuse unless the model provably runs on this Mac
  --effort LEVEL     How hard the model thinks, for models that know this
  --max-turns N      Give up after N model calls. Default: 50
  --voice            Listen and show answers on the screen. With doctor:
                     include Microphone permission
  --speak            Also speak answers aloud with Phonon
  --camera           Point, click and draw with your hand in front of the camera.
                     You can also say "turn on the camera", or off
  --metrics FILE     Add a line of JSON about speed and outcome per task

` + "`run` sends the key in TOOLAZY_API_KEY, if set, to the model server. For Claude,\n" +
	"you can also save a key in your keychain, with the TooLazy Menu Bar app."

// command is a parsed command line.
type command struct {
	name     string
	options  desktop.Options
	provider string
	model    string
	baseURL  string
	effort   string
	local    bool
	maxTurns int
	direct   bool
	voice    bool
	speak    bool
	camera   bool
	noWidget bool
	metrics  string
	request  bool
	where    string // the model runs, for the person to read
	away     bool   // the model doesn't run on this Mac
	opened   bool   // from Finder, so there's no terminal
	task     string
}

func parseCommand(arguments []string) (command, error) {
	parsed := command{name: "help", options: desktop.Options{Images: true, PermissionMode: desktop.Balanced}, provider: provider.OpenAI, maxTurns: 50}
	if len(arguments) > 0 {
		parsed.name, arguments = arguments[0], arguments[1:]
	}
	var words []string
	for len(arguments) > 0 {
		argument := arguments[0]
		arguments = arguments[1:]
		var value string
		switch argument {
		case "--app", "--model", "--base-url", "--max-turns", "--display", "--metrics", "--provider", "--effort":
			if len(arguments) == 0 {
				return parsed, notice.Errorf("%s needs a value", argument)
			}
			value, arguments = arguments[0], arguments[1:]
		}
		switch argument {
		case "--app":
			parsed.options.Apps = append(parsed.options.Apps, value)
		case "--no-images":
			parsed.options.Images = false
		case "--grid":
			parsed.options.Grid = true
		case "--provider":
			if value != provider.OpenAI && value != provider.Claude {
				return parsed, notice.Errorf("--provider must be openai or claude. For Ollama, llama.cpp and other servers with OpenAI's format, use openai with --base-url")
			}
			parsed.provider = value
		case "--effort":
			parsed.effort = value
		case "--local":
			parsed.local = true
		case "--speak":
			parsed.speak = true
		case "--no-widget":
			parsed.noWidget = true
		case "--model":
			parsed.model = value
		case "--base-url":
			if !validURL(value) {
				return parsed, notice.Errorf("Not a valid URL: %s", value)
			}
			parsed.baseURL = value
		case "--max-turns":
			turns, err := strconv.Atoi(value)
			if err != nil || turns <= 0 {
				return parsed, notice.Errorf("--max-turns needs a positive number")
			}
			parsed.maxTurns = turns
		case "--display":
			display, err := strconv.Atoi(value)
			if err != nil || display <= 0 {
				return parsed, notice.Errorf("--display needs a number from 1")
			}
			parsed.options.Display = display
		case "--direct":
			parsed.direct = true
		case "--voice":
			parsed.voice = true
		case "--camera":
			parsed.camera = true
		case "--metrics":
			parsed.metrics = value
		case "--request":
			parsed.request = true
		default:
			if argument == "--help" || argument == "-h" && len(words) == 0 {
				return command{name: "help"}, nil
			}
			if strings.HasPrefix(argument, "--") {
				return parsed, notice.Errorf("Unknown option %s\n\n%s", argument, usage)
			}
			words = append(words, argument)
		}
	}
	parsed.task = strings.Join(words, " ")
	if parsed.baseURL == "" {
		parsed.baseURL = map[string]string{provider.OpenAI: provider.OllamaURL, provider.Claude: provider.ClaudeURL}[parsed.provider]
	}

	switch parsed.name {
	case "doctor", "mcp", "see", "displays", "help", "--help", "-h", "version", "run":
	default:
		return parsed, notice.Errorf("Unknown command %s\n\n%s", parsed.name, usage)
	}
	if parsed.direct && parsed.name != "run" {
		return parsed, notice.Errorf("--direct only works with run")
	}
	if parsed.name != "run" && (parsed.speak || parsed.camera || parsed.local || parsed.effort != "" || parsed.metrics != "" || (parsed.voice && parsed.name != "doctor")) {
		return parsed, notice.Errorf("--voice, --speak, --camera, --local, --effort and --metrics only work with run")
	}
	return parsed, nil
}

// whenOpened is what opening the app does: listen, with a model the person picks.
// Thinking is off for models on this Mac (see prepare), to keep them quick.
var whenOpened = []string{"run", "--voice"}

// AppKit only works on the thread the process started with, so keep main there.
func init() { runtime.LockOSThread() }

func main() {
	if len(os.Args) > 1 && (os.Args[1] == "ink" || os.Args[1] == "gestures") {
		displays := mac.Displays()
		if len(displays) == 0 {
			fmt.Fprintln(os.Stderr, "No display")
			os.Exit(1)
		}
		if os.Args[1] == "gestures" {
			gestureCommand(displays[0].Bounds, displays[0].Scale)
			return
		}
		runInk(displays[0].Bounds, displays[0].Scale, false)
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "remote" {
		os.Exit(remoteCommand(os.Args[2:]))
	}
	arguments, opened := os.Args[1:], mac.Opened()
	if opened {
		arguments = whenOpened
	}
	parsed, err := parseCommand(arguments)
	if err != nil {
		notice.Logf("%v", err)
		os.Exit(1)
	}
	parsed.opened = opened
	mac.BecomeItself()
	switch parsed.name {
	case "help", "--help", "-h":
		fmt.Println(usage)
		return
	case "version":
		fmt.Println(version.Current)
		return
	case "doctor":
		// Asking shows a window, which needs the application loop below.
		if !parsed.request {
			os.Exit(doctor(false, parsed.voice))
		}
	case "displays":
		for index, display := range mac.Displays() {
			fmt.Println(describeDisplay(index+1, display))
		}
		return
	}

	mac.Prepare()
	keyboard.LoadLayout()
	// AppKit owns the main thread for the overlay and approval prompts; the AI
	// side runs beside it.
	go func() {
		code := serve(parsed)
		mac.ReleaseInputs()
		os.Exit(code)
	}()
	// However we're ended, don't leave a button or key held down.
	ended := make(chan os.Signal, 1)
	signal.Notify(ended, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		<-ended
		mac.ReleaseInputs()
		os.Exit(130)
	}()
	mac.Run()
}

func describeDisplay(number int, display mac.Display) string {
	text := fmt.Sprintf("%d: %.0fx%.0f points at %.0f,%.0f, %gx", number,
		display.Bounds.W, display.Bounds.H, display.Bounds.X, display.Bounds.Y, display.Scale)
	if display.Main {
		text += " (main)"
	}
	return text
}

// doctor reports on permissions and returns the exit code.
func doctor(request, voice bool) int {
	asked := permission.Mac{}
	if request {
		needed := slices.Concat(permission.ToAct, permission.ToSee)
		if voice {
			needed = append(needed, permission.ToListen...)
		}
		permission.SetUp(asked, needed, 2*time.Minute, func(text string) { notice.Printf("%s\n", text) })
	}
	ready := true
	for _, wanted := range slices.Concat(permission.ToAct, permission.ToSee, permission.ToListen) {
		state, why := asked.State(wanted).String(), wanted.Why
		switch wanted {
		case permission.Accessibility:
			if asked.State(wanted) != mac.Granted {
				state, ready = "MISSING", false
			}
		case permission.Recording:
			if asked.State(wanted) != mac.Granted {
				state = "off"
			}
			why += "; asked for once it's needed"
		default:
			why += "; only for voice"
		}
		fmt.Printf("%-19s %-14s (%s)\n", wanted.Name, state, why)
	}
	if ready {
		return 0
	}
	if launcher := asked.Launcher(); launcher != permission.Itself {
		notice.Printf("\nmacOS gives these to the app that starts toolazy, here %s. If you start toolazy from "+
			"another app too, such as an AI app, that one needs them as well. Install TooLazy as an app, and it "+
			"has its own.", phrase.OrElse(launcher, "unknown"))
	}
	if !request {
		fmt.Println("Run `toolazy doctor --request`, and macOS will ask you.")
	}
	return 1
}

// errNotLocal is for a model that --local rules out.
var errNotLocal = notice.Errorf("You asked for --local, so nothing was sent.")

// settle checks that the chosen model can do the job and may be used, and tells
// the person where it runs.
func settle(ctx context.Context, parsed *command) error {
	home := provider.ResidenceOf(ctx, parsed.baseURL, parsed.model)
	if home.Down != nil {
		return home.Down
	}
	parsed.where, parsed.away = home.Text, home.Locality != provider.OnThisMac
	notice.Logf("%s.", home.Text)
	if parsed.local && home.Locality != provider.OnThisMac {
		return errNotLocal
	}
	images, err := home.Suits(parsed.model)
	if err != nil {
		return err
	}
	if !images && parsed.options.Images {
		parsed.options.Images = false
		notice.Logf("It can't see pictures, so it only gets the list of what's on the screen.")
	}
	if home.Grid && !parsed.options.Grid {
		parsed.options.Grid = true
		notice.Logf("It gives positions on a 0-1000 grid, so --grid is on.")
	}
	if parsed.provider == provider.Claude && provider.IsAnthropic(parsed.baseURL) {
		notice.Logf("If its safety checks decline something, Anthropic may have another Claude model answer.")
	}
	return nil
}

// brain is a model that's ready to work, with the options that suit it.
type brain struct {
	command
	chat provider.Provider
}

// fit is the command with the options that suit a model, if it can do the job and may
// be used. asked is what the person asked for, before settling on any model.
func fit(ctx context.Context, asked command, model string) (command, error) {
	asked.model = model
	if err := settle(ctx, &asked); err != nil {
		return asked, err
	}
	if asked.opened && asked.effort == "" && !asked.away {
		asked.effort = "none"
	}
	return asked, nil
}

// prepare starts a conversation with a model that fits.
func prepare(ctx context.Context, asked command, model string, requests *int) (*brain, error) {
	asked, err := fit(ctx, asked, model)
	if err != nil {
		return nil, err
	}
	chat, err := provider.New(asked.provider, asked.baseURL, model, asked.effort, requests)
	if err != nil {
		return nil, err
	}
	return &brain{asked, chat}, nil
}

// chooseModel has the person pick a model. It returns "" if they'd rather not.
func chooseModel(asked command, current string) (string, error) {
	models, err := provider.Models(context.Background(), asked.provider, asked.baseURL, asked.local)
	if err != nil {
		return "", err
	}
	endpoint, _ := url.Parse(asked.baseURL)
	return mac.ChooseModel(endpoint.Host, models, current), nil
}

// serve does what was asked and returns the exit code.
func serve(parsed command) int {
	switch parsed.name {
	case "doctor":
		return doctor(parsed.request, parsed.voice)
	case "see":
		engine := desktop.New(parsed.options, &desktop.MacHost{}, session.New(nil))
		result := desktop.CallTool(engine, "see", map[string]any{"image": false})
		fmt.Println(result.Text)
		if result.IsError {
			return 1
		}
	case "mcp":
		serveMCP(parsed)
	case "run":
		if err := runTasks(parsed); err != nil {
			notice.Logf("%v", err)
			if parsed.opened {
				mac.Alert(err.Error())
			}
			return 1
		}
	}
	return 0
}

// checkVersions has the menu say when there's a newer TooLazy, and returns what to do
// with the person's choices about that. update installs it, for the app the person
// opened; without it, it only tells them. say is told once if this TooLazy is new.
func checkVersions(update *updater, say func(string)) (choose func(mac.Command)) {
	folder, err := supportFolder()
	if err != nil {
		notice.Logf("Can't check for updates: %v.", err)
		return func(mac.Command) {}
	}
	var mu sync.Mutex
	var said version.Version
	line, news, failed, on := "", "", false, true
	// change changes what the menu says, and shows that.
	change := func(change func()) {
		mu.Lock()
		defer mu.Unlock()
		change()
		mac.ShowVersion(line, news, on)
	}
	if update != nil && updated(folder, version.Current) {
		line, news = fmt.Sprintf("Updated to %s: See What's New…", version.Current), "Updated"
		notice.Logf("TooLazy was updated to %s. What's new: %s", version.Current, version.Page)
		say(fmt.Sprintf("TooLazy was updated to %s.", version.Current))
		time.AfterFunc(15*time.Minute, func() { change(func() { news = "" }) }) // the line stays
	}
	if update != nil {
		update.show = func(step updateStep, to version.Version) {
			change(func() {
				failed = step == updateFailed
				line = fmt.Sprintf(map[updateStep]string{
					building:      "Getting Version %s…",
					waitingToRest: "Version %s Installs When TooLazy Is Idle…",
					updateFailed:  "Couldn't Update to %s: See Why…",
				}[step], to)
				news = ""
				if failed {
					news = "Update failed"
				}
			})
		}
	}
	checker := version.NewChecker(folder, func(latest version.Version, checking bool) {
		newer := latest != (version.Version{})
		change(func() {
			on = checking
			if newer && latest != said {
				notice.Logf("TooLazy %s is available, and this is %s. What's new: %s", latest, version.Current, version.Page)
				line, news, failed, said = fmt.Sprintf("Version %s Is Available…", latest), "Update", false, latest
			} else if !newer && said != latest {
				line, news, failed, said = "", "", false, latest
			}
		})
		if update != nil {
			update.allowed.Store(checking)
			if newer {
				update.offer(latest)
			}
		}
	})
	go checker.Run()
	return func(chosen mac.Command) {
		if chosen == mac.CheckingCommand {
			checker.Toggle()
			return
		}
		page := version.Page
		change(func() {
			news = ""
			if failed {
				page = filepath.Join(folder, updateLog)
			}
		})
		if err := exec.Command("/usr/bin/open", page).Run(); err != nil {
			notice.Logf("Couldn't open %s: %v.", page, err)
		}
	}
}

func serveMCP(parsed command) {
	mac.ShowStatus(false, false)
	control := session.New(mac.SetStatus)
	control.Doing(session.Idle)
	// There's no task of ours to end, so after a stop the next step has to ask.
	go control.Obey(mac.StopUser, func() {}, func() {}, func(bool) {}, checkVersions(nil, nil))
	engine := desktop.New(parsed.options, &desktop.MacHost{}, control)
	settings := newLive(controlled.MCP, parsed, brain{command: parsed}, control)
	settings.halt = mac.StopUser
	settings.startWidget = func() {
		mac.ShowWidget(false, false)
		go (&avatar.Avatar{Session: control}).Run(mac.SetWidget)
	}
	defer settings.listen()()
	limits := parsed.options
	// AI apps start their servers long before they need them, if ever. So nothing
	// shows up and macOS asks nothing until the first call.
	var first sync.Once
	call := func(name string, arguments map[string]any) tool.Result {
		if now, changed := settings.take(); changed {
			limit(engine, limits, now.options)
			if now.options.Images != limits.Images || now.options.Grid != limits.Grid {
				engine.Serve(now.options.Images, now.options.Grid)
			}
			limits = now.options
		}
		first.Do(func() {
			if settings.wantsWidget() {
				settings.ShowWidget(true)
			}
			go permission.SetUp(permission.Mac{}, permission.ToAct, 2*time.Minute, func(text string) { notice.Logf("%s", text) })
		})
		return desktop.CallTool(engine, name, arguments)
	}
	mcp.Server{Call: call, Begin: control.Begin, Cancel: control.Abort}.Run(os.Stdin, os.Stdout)
}

func runTasks(parsed command) error {
	direct, mode := parsed.direct, controlled.Run
	if direct {
		mode = controlled.Direct
	}
	key := &claudeKey{keychain: mac.Secret("Claude API key"), check: provider.CheckKey}
	provider.SavedKey = key.read
	provider.SavedToken = readToken
	folder, err := supportFolder()
	kept := "" // where to keep how captions look
	if err == nil {
		kept = folder
	}
	if parsed.opened && err == nil {
		again := false
		if parsed, again = goOn(folder, parsed); !again {
			if parsed, err = remembered(folder, parsed); err != nil {
				notice.Logf("Couldn't use the settings from last time: %v.", err)
			}
		}
	}
	if !direct && parsed.model == "" {
		model, err := chooseModel(parsed, "")
		if err != nil {
			return err
		}
		parsed.model = model
		if parsed.model == "" {
			return nil // Cancelled before requesting desktop or microphone access.
		}
	}
	requests := 0
	asked, first := parsed, &brain{command: parsed}
	if direct {
		notice.Logf("Direct desktop control. Try “open Raven Terminal”, “new tab”, “type hello” or “read my screen”.")
	} else {
		var err error
		if first, err = prepare(context.Background(), asked, parsed.model, &requests); err != nil {
			return err
		}
		parsed = first.command
	}
	mac.ShowStatus(true, !direct)
	var away *phones // set before anything else can use the session
	control := session.New(func(status mac.Status) {
		mac.SetStatus(status)
		if away != nil {
			away.show(status)
		}
	})
	control.Doing(session.Idle)
	audio := &voice.Local{ListenOnly: !parsed.speak}
	defer audio.Close()
	voice := &voice.Voice{Ear: audio, Mouth: audio, Session: control, AloudAlways: parsed.speak, OnScreenOnly: !parsed.speak}
	sloth := &avatar.Avatar{Session: control, Voice: voice, Apply: styleCaptions}
	voice.Caption = sloth.Caption
	say := voice.Say
	if !direct && kept != "" && claimPhones(kept) {
		away = newPhones(mac.Secret(remoteSecret), control, sloth.Caption)
		say = func(text string) { voice.Say(text); away.said(text) }
	}
	byHand := &handSwitch{display: parsed.options.Display, control: control, say: voice.Say}
	control.Local = byHand.asked
	byHand.changed = mac.ShowCamera
	mac.ShowCamera(false)
	if kept != "" {
		look, err := avatar.LoadLook(kept)
		if err == nil {
			err = sloth.UseLook(look)
		}
		if err != nil {
			notice.Logf("Captions look as usual: %v.", err)
		}
		sloth.Keep = func(look avatar.Look) error { return avatar.SaveLook(kept, look) }
	}
	settings := newLive(mode, asked, *first, control)
	settings.requests, settings.voice, settings.audio, settings.sloth = &requests, voice, audio, sloth
	settings.suggest = mac.RememberModel
	settings.byHand = byHand
	settings.phones = away
	if !direct {
		settings.key = key
		settings.tokens = serverToken
	}
	var ready atomic.Bool
	settings.startWidget = func() {
		// Show the sloth during setup without queuing microphone clicks
		// that could turn listening back off as soon as it starts.
		mac.ShowWidget(ready.Load(), ready.Load())
		go sloth.Run(mac.SetWidget)
	}
	if parsed.opened {
		settings.remember = func(now controlled.Settings) error { return remember(folder, now) }
	}
	if !parsed.noWidget {
		settings.ShowWidget(true)
	}
	defer settings.listen()()
	asking := func(text string) {
		control.Doing(session.Asking)
		notice.Logf("%s", text)
	}
	if !permission.SetUp(permission.Mac{}, permission.ToAct, 2*time.Minute, asking) {
		return notice.Errorf("TooLazy can't start without this permission.")
	}
	control.Doing(session.Idle)
	if parsed.speak {
		notice.Logf("Phonon speech output is on.")
	} else if parsed.voice {
		notice.Logf("Listening with local lfm3-audio. Replies appear on screen. Use --speak for spoken replies.")
	}
	if parsed.voice {
		if err := voice.SetListening(true); err != nil {
			notice.Logf("Couldn't start listening: %v. You can still type tasks.", err)
		}
	}
	if parsed.away {
		sloth.Caption(parsed.where + ".")
	}

	var choosing sync.Mutex
	switchModel := func() {
		if !choosing.TryLock() {
			return // the question is already on the screen
		}
		defer choosing.Unlock()
		using := settings.settings()
		model, err := chooseModel(asked.with(using), using.Model)
		if err == nil && (model == "" || model == using.Model) {
			return
		}
		if err == nil {
			// Along with its server, in case that changed while the person chose.
			err = settings.Set(changeOf(map[string]any{"model": model, "provider": using.Provider, "base_url": using.BaseURL}))
		}
		if err != nil {
			mac.Alert(fmt.Sprintf("Still using %s. %v", settings.settings().Model, err))
		}
	}
	var update *updater
	if parsed.opened && kept != "" {
		update = &updater{folder: kept, source: mainSource, rest: restFor,
			// Restarting would end a task, a question, and what was drawn by hand.
			resting: func() bool {
				doing, working, paused := control.Now()
				return !working && !paused && (doing == session.Idle || doing == session.Listening) &&
					len(control.Waiting()) == 0 && !byHand.isOn()
			},
			leave: func(to version.Version) error {
				sloth.Caption(fmt.Sprintf("Updating TooLazy to %s. Back in a moment.", to))
				return keepForRestart(kept, settings.settings())
			}}
	}
	go control.Obey(func() {}, sloth.ToggleMicrophone, switchModel, byHand.turn, checkVersions(update, sloth.Caption))
	ready.Store(true)
	if settings.wantsWidget() {
		mac.ShowWidget(true, true)
	}
	engine := desktop.New(parsed.options, &awayHost{&desktop.MacHost{}, away}, control)
	engine.Tell, engine.Routines = say, kept
	byHand.attach(engine)
	defer byHand.off()
	if parsed.camera {
		byHand.on()
	}
	if !parsed.noWidget {
		engine.Reading = func(text string) { notice.Logf("%s", text) }
	}
	call := func(name string, arguments map[string]any) tool.Result {
		switch name {
		case "captions":
			return sloth.Restyle(arguments)
		case "camera_off":
			return byHand.offForModel()
		}
		return desktop.CallTool(engine, name, arguments)
	}
	if away != nil {
		call = away.using(call)
	}
	worker := agent.New(first.chat, parsed.model, &requests, parsed.maxTurns, call)
	worker.Session, worker.Speaker, worker.Situation = control, voice, engine.Situation
	if away != nil {
		away.attach(worker)
		away.engine.Store(engine)
		away.server.Start()
		defer away.server.Close()
	}
	if parsed.task != "" {
		control.Add(parsed.task)
		control.Close() // only this, and what's said or added meanwhile
	} else if !parsed.opened { // else tasks come from the sloth and the menu bar, until Quit
		go readTasks(control, os.Stdin, true)
	}
	quick := engine.Quick
	if direct {
		quick = engine.Direct
	}
	using := *first
	err = agent.Work(worker, control, parsed.metrics, func(task string) (string, bool, error) {
		if away != nil {
			away.started(task)
			away.working.Lock()
			defer away.working.Unlock()
		}
		if now, changed := settings.take(); changed {
			limit(engine, using.options, now.options)
			if now.chat != using.chat {
				worker.Switch(now.chat, now.model)
			}
			if now.chat != using.chat || now.options.Images != using.options.Images || now.options.Grid != using.options.Grid {
				engine.Serve(now.options.Images, now.options.Grid)
			}
			if now.chat != nil {
				now.chat.Think(now.effort)
			}
			worker.Limit(now.maxTurns)
			using = now
		}
		if away != nil {
			away.restrict(engine, using.options.PermissionMode)
		}
		return quick(task)
	}, say)
	voice.Finish()
	return err
}

const chatHelp = `Type a task, and more while it works: they wait their turn. Also:
  /now TEXT   tell the AI something about the task it's working on
  /queue      list the waiting tasks      /clear   forget them
  /pause      /resume      /stop`

// readTasks takes tasks and commands from the keyboard until the input ends.
// With last, no more tasks can come after that.
func readTasks(session *session.Session, in io.Reader, last bool) {
	if last {
		defer session.Close()
	}
	notice.Logf("%s", chatHelp)
	reader := bufio.NewReader(in)
	for {
		line, err := reader.ReadString('\n')
		if line = strings.TrimSpace(line); line != "" {
			if reply := chatLine(session, line); reply != "" {
				notice.Logf("%s", reply)
			}
		}
		if err != nil {
			return
		}
	}
}

// chatLine handles one typed line and returns what to tell the person.
func chatLine(session *session.Session, line string) string {
	word, rest, _ := strings.Cut(line, " ")
	switch word {
	case "/now":
		session.Say(rest)
	case "/pause":
		session.Pause()
		return "Paused. /resume to go on."
	case "/resume":
		session.Resume()
	case "/stop":
		session.Stop()
	case "/clear":
		return fmt.Sprintf("Forgot %d task(s).", session.Clear())
	case "/queue":
		waiting := session.Waiting()
		for index := range waiting {
			waiting[index] = fmt.Sprintf("%d. %s", index+1, waiting[index])
		}
		return phrase.OrElse(strings.Join(waiting, "\n"), "Nothing is waiting.")
	default:
		if strings.HasPrefix(word, "/") {
			return chatHelp
		}
		session.Add(line)
	}
	return ""
}

// styleCaptions shows captions with a look from now on.
func styleCaptions(look avatar.Look) error {
	color, _ := strconv.ParseInt(strings.TrimPrefix(look.Color, "#"), 16, 32)
	background, _ := strconv.ParseInt(strings.TrimPrefix(look.Background, "#"), 16, 32)
	return mac.StyleCaptions(look.Font, look.Size, int(color), int(background))
}
