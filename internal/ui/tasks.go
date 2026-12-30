package ui

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

var frames = []rune("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏")

type task struct {
	name, text string
	done       bool
	err        error
}

func (t task) line(frame, size int) string {
	mark := Accent(string(frames[frame%len(frames)]))
	if t.done {
		mark = Green("✓")
	}
	text := t.text
	if t.err != nil {
		mark = Red("✗")
		text = strings.ReplaceAll(t.err.Error(), "\n", "\n"+strings.Repeat(" ", size+6))
	}
	return "  " + mark + " " + Pad(t.name, size) + "  " + text
}

func Tasks(names []string, pending string, run func(name string) (string, error)) bool {
	size := 0
	tasks := make([]task, len(names))
	for i, name := range names {
		size = max(size, len(name))
		tasks[i] = task{name: name, text: Dim(pending)}
	}

	var lock sync.Mutex
	var group sync.WaitGroup
	for i := range tasks {
		group.Go(func() {
			text, err := run(tasks[i].name)
			lock.Lock()
			defer lock.Unlock()
			tasks[i].text, tasks[i].err, tasks[i].done = text, err, true
		})
	}
	finished := make(chan struct{})
	go func() { group.Wait(); close(finished) }()

	drawn := 0
	draw := func(frame int) {
		lock.Lock()
		defer lock.Unlock()
		var out strings.Builder
		if drawn > 0 {
			fmt.Fprintf(&out, "\x1b[%dA\r\x1b[J", drawn)
		}
		for _, t := range tasks {
			out.WriteString(t.line(frame, size) + "\n")
		}
		text := out.String()
		fmt.Print(text)
		drawn = strings.Count(text, "\n")
	}

	if Out {
		tick := time.NewTicker(80 * time.Millisecond)
		defer tick.Stop()
		for frame := 0; ; frame++ {
			draw(frame)
			select {
			case <-tick.C:
				continue
			case <-finished:
			}
			break
		}
	} else {
		<-finished
	}
	draw(0)

	for _, t := range tasks {
		if t.err != nil {
			return false
		}
	}
	return true
}
