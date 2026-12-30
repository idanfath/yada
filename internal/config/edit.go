package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

func networkOf(line string) (string, bool) {
	line = strings.TrimSpace(line)
	if fields := strings.Fields(line); len(fields) < 2 || fields[0] != networkField {
		return "", false
	}
	return strings.TrimSpace(strings.TrimPrefix(line, networkField)), true
}

func isEncrypt(line string) bool {
	fields := strings.Fields(line)
	return len(fields) > 0 && fields[0] == encryptField
}

func appendLine(text, title, line string) string {
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	if title != "" {
		text += "\n# " + title + "\n"
	}
	return text + line + "\n"
}

func (c *Config) edit(change func(text string) string) error {
	file, err := filepath.EvalSymlinks(c.Path)
	if err != nil {
		return err
	}
	info, err := os.Stat(file)
	if err != nil {
		return err
	}
	old, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	text := change(string(old))
	if text == string(old) {
		return nil
	}
	temporary, err := os.CreateTemp(filepath.Dir(file), ".devices-*")
	if err != nil {
		return err
	}
	defer os.Remove(temporary.Name())
	_, err = temporary.WriteString(text)
	if err == nil {
		err = temporary.Chmod(info.Mode().Perm())
	}
	if closed := temporary.Close(); err == nil {
		err = closed
	}
	if err != nil {
		return err
	}
	return os.Rename(temporary.Name(), file)
}

func (c *Config) Trust(network string) error {
	err := c.edit(func(text string) string {
		title := ""
		if len(c.Networks) == 0 {
			title = "Networks where yada may reach devices over Wi-Fi"
		}
		return appendLine(text, title, networkField+"  "+network)
	})
	if err == nil {
		c.Networks = append(c.Networks, network)
	}
	return err
}

func (c *Config) Distrust(network string) error {
	matches := func(name string) bool { return name == network }
	err := c.edit(func(text string) string {
		var kept strings.Builder
		for line := range strings.Lines(text) {
			if name, ok := networkOf(line); !ok || !matches(name) {
				kept.WriteString(line)
			}
		}
		return kept.String()
	})
	if err == nil {
		c.Networks = slices.DeleteFunc(c.Networks, matches)
	}
	return err
}

func (c *Config) SetEncrypt(on bool) error {
	setting := encryptField + " off"
	if on {
		setting = encryptField + " on"
	}
	err := c.edit(func(text string) string {
		var changed strings.Builder
		found := false
		for line := range strings.Lines(text) {
			if !isEncrypt(line) {
				changed.WriteString(line)
			} else if !found {
				found = true
				changed.WriteString(setting + "\n")
			}
		}
		if !found && on {
			return appendLine(text, "Encrypted Wi-Fi, experimental", setting)
		}
		return changed.String()
	})
	if err == nil {
		c.Encrypt = on
	}
	return err
}
