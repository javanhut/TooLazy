//go:build darwin

package agent

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"toolazy/src/internal/notice"
	"toolazy/src/internal/phrase"
	"toolazy/src/internal/session"
	"toolazy/src/internal/wire"
)

// Work runs tasks until there are none left and none will come. Plain commands go
// to quick, and the rest to the model, which speaks for itself; say is for what it
// didn't. It returns the last task's error.
func Work(agent *Agent, session *session.Session, metrics string, quick func(string) (string, bool, error), say func(string)) error {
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
			notice.Logf("%s", text)
		} else {
			fmt.Println(text)
		}
		// Speaking after each dictated phrase can drown out the next one.
		if failed != nil || (done && !strings.HasPrefix(task, phrase.TypeOrder)) {
			say(text)
		}
		notice.Logf("(%s)", agent.Last)
		if err := appendMetrics(metrics, agent.Last); err != nil {
			notice.Logf("Couldn't write %s: %v", metrics, err)
		}
	}
}

// appendMetrics adds a line about a task to a file, if there is one.
func appendMetrics(path string, metrics Metrics) error {
	if path == "" {
		return nil
	}
	line, err := wire.Encode(struct {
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
