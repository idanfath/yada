package indicator

import (
	_ "embed"
	"fmt"
	"io"
	"os/exec"
	"time"
)

//go:embed indicator.py
var script string

type Indicator struct {
	process *exec.Cmd
	input   io.WriteCloser
}

func Start() *Indicator {
	process := exec.Command("/usr/bin/python3", "-I", "-c", script)
	input, err := process.StdinPipe()
	if err != nil || process.Start() != nil {
		return nil
	}
	return &Indicator{process: process, input: input}
}

func (i *Indicator) Show(color, text string, duration time.Duration, pulse bool) {
	if i == nil {
		return
	}
	flag := 0
	if pulse {
		flag = 1
	}
	fmt.Fprintf(i.input, "%s\t%s\t%d\t%d\n", color, text, duration.Milliseconds(), flag)
}

func (i *Indicator) Close() {
	if i != nil {
		i.process.Process.Kill()
		i.process.Wait()
	}
}
