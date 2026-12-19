// Command toolazy lets any AI see and control this Mac.
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"toolazy/src/internal/mac"
)

const usage = `toolazy: let any AI use this Mac.

  toolazy doctor [--request]     Check permissions, and have macOS ask you for them
  toolazy mcp                    Serve MCP over stdio, for AI apps such as Claude and Cursor
  toolazy run --model M [TASK]   Run a task with a model of your choice (no TASK: chat)
  toolazy see                    Print what an AI would see right now
  toolazy displays               List the displays, for --display

Options
  --app NAME         Only see and use this app. Repeat for several.
  --no-images        Never send screenshots, for models without vision
  --grid             The model gives positions on a 0-1000 grid (Gemini, Qwen)
  --display N        Use this display. Default: the main one
  --no-widget        Don't show the sloth. The menu bar item stays

With run
  --provider NAME    openai: any server with OpenAI's chat format, such as Ollama or
                     llama.cpp (default). claude: Anthropic's API, or one like it
  --base-url URL     Model server. Default: http://localhost:11434/v1 (Ollama), or
                     Anthropic's for claude
  --local            Refuse unless the model provably runs on this Mac
  --effort LEVEL     How hard the model thinks, for models that know this
  --max-turns N      Give up after N model calls. Default: 50
  --voice            Start with the microphone on, and speak the answers. With doctor:
                     include these permissions
  --speak            Speak the answers even while the microphone is off
  --metrics FILE     Add a line of JSON about speed and outcome per task

` + "`run` sends the key in TOOLAZY_API_KEY, if set, to the model server."

// command is a parsed command line.
type command struct {
	name     string
	options  Options
	provider string
	model    string
	baseURL  string
	effort   string
	local    bool
	maxTurns int
	voice    bool
	speak    bool
	noWidget bool
	metrics  string
	request  bool
	task     string
}

func parseCommand(arguments []string) (command, error) {
	parsed := command{name: "help", options: Options{Images: true}, provider: openAI, maxTurns: 50}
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
				return parsed, fail("%s needs a value", argument)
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
			if value != openAI && value != claude {
				return parsed, fail("--provider must be openai or claude. For Ollama, llama.cpp and other servers with OpenAI's format, use openai with --base-url")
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
			address, err := url.Parse(value)
			if err != nil || (address.Scheme != "http" && address.Scheme != "https") || address.Host == "" {
				return parsed, fail("Not a valid URL: %s", value)
			}
			parsed.baseURL = value
		case "--max-turns":
			turns, err := strconv.Atoi(value)
			if err != nil || turns <= 0 {
				return parsed, fail("--max-turns needs a positive number")
			}
			parsed.maxTurns = turns
		case "--display":
			display, err := strconv.Atoi(value)
			if err != nil || display <= 0 {
				return parsed, fail("--display needs a number from 1")
			}
			parsed.options.Display = display
		case "--voice":
			parsed.voice = true
		case "--metrics":
			parsed.metrics = value
		case "--request":
			parsed.request = true
		default:
			if strings.HasPrefix(argument, "--") {
				return parsed, fail("Unknown option %s\n\n%s", argument, usage)
			}
			words = append(words, argument)
		}
	}
	parsed.task = strings.Join(words, " ")
	if parsed.baseURL == "" {
		parsed.baseURL = map[string]string{openAI: ollamaURL, claude: claudeURL}[parsed.provider]
	}

	switch parsed.name {
	case "doctor", "mcp", "see", "displays", "help", "--help", "-h":
	case "run":
		if parsed.model == "" && isAnthropic(parsed.baseURL) && parsed.provider == claude {
			parsed.model = claudeModel
		}
		if parsed.model == "" {
			return parsed, fail("run needs --model, e.g. --model gemma4")
		}
	default:
		return parsed, fail("Unknown command %s\n\n%s", parsed.name, usage)
	}
	if parsed.name != "run" && (parsed.speak || parsed.local || parsed.effort != "" || parsed.metrics != "" || (parsed.voice && parsed.name != "doctor")) {
		return parsed, fail("--voice, --speak, --local, --effort and --metrics only work with run")
	}
	return parsed, nil
}

// AppKit only works on the thread the process started with, so keep main there.
func init() { runtime.LockOSThread() }

func main() {
	parsed, err := parseCommand(os.Args[1:])
	if err != nil {
		logf("%v", err)
		os.Exit(1)
	}
	switch parsed.name {
	case "help", "--help", "-h":
		fmt.Println(usage)
		return
	case "doctor":
		os.Exit(doctor(parsed.request, parsed.voice))
	case "displays":
		for index, display := range mac.Displays() {
			fmt.Println(describeDisplay(index+1, display))
		}
		return
	}

	mac.Prepare()
	loadLayout()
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
	asked := macPrivacy{}
	if request {
		needed := toAct
		if voice {
			needed = append(needed[:len(needed):len(needed)], toListen...)
		}
		setUp(asked, needed, 2*time.Minute, func(text string) { fmt.Println(text + "\n") })
	}
	ready := true
	for _, wanted := range append(toAct[:len(toAct):len(toAct)], toListen...) {
		state, why := asked.State(wanted).String(), wanted.why
		if wanted == accessibility || wanted == recording {
			if asked.State(wanted) != mac.Granted {
				state, ready = "MISSING", false
			}
		} else {
			why += "; only for voice"
		}
		fmt.Printf("%-19s %-14s (%s)\n", wanted.name, state, why)
	}
	if ready {
		return 0
	}
	fmt.Printf(`
macOS gives these to the app that starts toolazy, here %s. If you start toolazy from
another app too, such as an AI app, that one needs them as well.
`, orElse(asked.Launcher(), "unknown"))
	if !request {
		fmt.Println("Run `toolazy doctor --request`, and macOS will ask you.")
	}
	return 1
}

const ollamaURL = "http://localhost:11434/v1"

// newChat starts a conversation with the model that was chosen. There's no other
// to fall back on: what the screen shows only ever goes where the person said.
func newChat(parsed command, requests *int) (provider, error) {
	key := os.Getenv("TOOLAZY_API_KEY")
	if parsed.provider != claude {
		return newOpenAIChat(parsed.baseURL, parsed.model, key, parsed.effort, requests), nil
	}
	token := ""
	if key == "" && isAnthropic(parsed.baseURL) { // keys for Anthropic go nowhere else
		key, token = os.Getenv("ANTHROPIC_API_KEY"), os.Getenv("ANTHROPIC_AUTH_TOKEN")
		if key == "" && token == "" {
			return nil, fail("Claude needs you to sign in. With Anthropic's command line tool: `ant auth login`, then\n" +
				"  export ANTHROPIC_AUTH_TOKEN=$(ant auth print-credentials --access-token)\n" +
				"Or set ANTHROPIC_API_KEY to an API key. Both are for a Claude Console account, which is separate from claude.ai.")
		}
	}
	return newClaudeChat(parsed.baseURL, parsed.model, key, token, parsed.effort, requests), nil
}

// settle checks that the chosen model can do the job and may be used, and tells
// the person where it runs.
func settle(ctx context.Context, parsed *command) error {
	home := residenceOf(ctx, parsed.baseURL, parsed.model)
	logf("%s.", home.text)
	if parsed.local && home.locality != onThisMac {
		return fail("You asked for --local, so nothing was sent.")
	}
	images, err := home.suits(parsed.model)
	if err != nil {
		return err
	}
	if !images && parsed.options.Images {
		parsed.options.Images = false
		logf("It can't see pictures, so it only gets the list of what's on the screen.")
	}
	if parsed.provider == claude && isAnthropic(parsed.baseURL) {
		logf("If its safety checks decline something, Anthropic may have another Claude model answer.")
	}
	return nil
}

// serve does what was asked and returns the exit code.
func serve(parsed command) int {
	switch parsed.name {
	case "see":
		desktop := newDesktop(parsed.options, &macHost{}, newSession(nil))
		result := callTool(desktop, "see", map[string]any{"image": false})
		fmt.Println(result.Text)
		if result.IsError {
			return 1
		}
	case "mcp":
		serveMCP(parsed)
	case "run":
		if err := runTasks(parsed); err != nil {
			logf("%v", err)
			return 1
		}
	}
	return 0
}

func serveMCP(parsed command) {
	mac.ShowStatus(false)
	session := newSession(mac.SetStatus)
	session.Doing(idle)
	// There's no task of ours to end, so after a stop the next step has to ask.
	go session.obey(mac.StopUser, func() {})
	desktop := newDesktop(parsed.options, &macHost{}, session)
	// AI apps start their servers long before they need them, if ever. So nothing
	// shows up and macOS asks nothing until the first call.
	var first sync.Once
	call := func(name string, arguments map[string]any) ToolResult {
		first.Do(func() {
			if !parsed.noWidget {
				mac.ShowWidget(false, false)
				go (&avatar{session: session}).run(mac.SetWidget)
			}
			go setUp(macPrivacy{}, toAct, 2*time.Minute, func(text string) { logf("%s", text) })
		})
		return callTool(desktop, name, arguments)
	}
	MCPServer{Call: call, Begin: session.Begin, Cancel: session.Abort}.Run(os.Stdin, os.Stdout)
}

func runTasks(parsed command) error {
	requests := 0
	chat, err := newChat(parsed, &requests)
	if err != nil {
		return err
	}
	if err := settle(context.Background(), &parsed); err != nil {
		return err
	}
	if !setUp(macPrivacy{}, toAct, 2*time.Minute, func(text string) { logf("%s", text) }) {
		return fail("TooLazy can't start without these permissions.")
	}

	mac.ShowStatus(true)
	session := newSession(mac.SetStatus)
	session.Doing(idle)
	voice := &Voice{ear: macEar{}, mouth: macMouth{}, session: session, aloudAlways: parsed.speak || parsed.voice}
	sloth := &avatar{session: session, voice: voice}
	voice.caption = sloth.Caption
	go session.obey(func() {}, sloth.toggleMicrophone)
	if !parsed.noWidget {
		mac.ShowWidget(true, true)
		go sloth.run(mac.SetWidget)
	}
	go mac.PrepareSpeech()
	if parsed.voice {
		if err := voice.SetListening(true); err != nil {
			return fail("Couldn't start listening: %v.", err)
		}
	}

	desktop := newDesktop(parsed.options, &macHost{}, session)
	agent := newAgent(chat, parsed.model, &requests, parsed.maxTurns, func(name string, arguments map[string]any) ToolResult {
		return callTool(desktop, name, arguments)
	})
	agent.session, agent.speaker = session, voice
	if parsed.task != "" {
		session.Add(parsed.task)
		session.Close() // only this, and what's said or added meanwhile
	} else {
		go readTasks(session, os.Stdin, true)
	}
	err = work(agent, session, parsed.metrics, desktop.Quick, voice.say)
	voice.Finish()
	return err
}

const chatHelp = `Type a task, and more while it works: they wait their turn. Also:
  /now TEXT   tell the AI something about the task it's working on
  /queue      list the waiting tasks      /clear   forget them
  /pause      /resume      /stop`

// readTasks takes tasks and commands from the keyboard until the input ends.
// With last, no more tasks can come after that.
func readTasks(session *Session, in io.Reader, last bool) {
	if last {
		defer session.Close()
	}
	logf("%s", chatHelp)
	reader := bufio.NewReader(in)
	for {
		line, err := reader.ReadString('\n')
		if line = strings.TrimSpace(line); line != "" {
			if reply := chatLine(session, line); reply != "" {
				logf("%s", reply)
			}
		}
		if err != nil {
			return
		}
	}
}

// chatLine handles one typed line and returns what to tell the person.
func chatLine(session *Session, line string) string {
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
		return orElse(strings.Join(waiting, "\n"), "Nothing is waiting.")
	default:
		if strings.HasPrefix(word, "/") {
			return chatHelp
		}
		session.Add(line)
	}
	return ""
}

// work runs tasks until there are none left and none will come. Plain commands go
// to quick, and the rest to the model, which speaks for itself; say is for what it
// didn't. It returns the last task's error.
func work(agent *Agent, session *Session, metrics string, quick func(string) (string, bool, error), say func(string)) error {
	var failed error
	for {
		ctx, task, ok := session.Next()
		if !ok {
			return failed
		}
		began := time.Now()
		text, done, err := quick(task)
		failed = err
		if done {
			took := time.Since(began).Seconds()
			agent.Last = Metrics{Model: "none", Outcome: "finished", Seconds: took, ToolSeconds: took, ToolCalls: 1}
			if err != nil {
				agent.Last.Outcome, agent.Last.ToolFailures = "error", 1
			}
		} else {
			text, failed = agent.Run(ctx, task)
		}
		session.Done()
		if failed != nil {
			text = failed.Error()
			logf("%s", text)
		} else {
			fmt.Println(text)
		}
		if done || failed != nil {
			say(text)
		}
		logf("(%s)", agent.Last)
		if err := appendMetrics(metrics, agent.Last); err != nil {
			logf("Couldn't write %s: %v", metrics, err)
		}
	}
}

// appendMetrics adds a line about a task to a file, if there is one.
func appendMetrics(path string, metrics Metrics) error {
	if path == "" {
		return nil
	}
	line, err := encode(struct {
		Time string `json:"time"`
		Metrics
	}{time.Now().UTC().Format(time.RFC3339), metrics})
	if err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = file.Write(append(line, '\n'))
	return errors.Join(err, file.Close())
}
