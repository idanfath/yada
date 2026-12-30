package control

import (
	"bytes"
	"context"
	"os/exec"
	"time"
)

func xclip(input []byte, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "xclip", append([]string{"-selection", "clipboard"}, args...)...)
	if input != nil {
		cmd.Stdin = bytes.NewReader(input)
		return nil, cmd.Run()
	}
	return cmd.Output()
}

func pcClipboard() []byte {
	targets, err := xclip(nil, "-o", "-t", "TARGETS")
	if err != nil {
		return nil
	}
	text := false
	for target := range bytes.FieldsSeq(targets) {
		switch string(target) {
		case "x-kde-passwordManagerHint":
			return nil
		case "UTF8_STRING":
			text = true
		}
	}
	if !text {
		return nil
	}
	content, err := xclip(nil, "-o", "-t", "UTF8_STRING")
	if err != nil {
		return nil
	}
	return content
}

func setPCClipboard(text []byte) { xclip(text, "-i") }
