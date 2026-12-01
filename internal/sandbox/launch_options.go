package sandbox

import (
	"fmt"
	"strings"
)

type parsedLaunchOptions struct {
	Envs        []envPair
	WrapperCmd  []string
	TrailingArg []string
}

func parseLaunchOptions(raw string) (parsedLaunchOptions, error) {
	tokens, err := SplitArgs(raw)
	if err != nil {
		return parsedLaunchOptions{}, err
	}
	if len(tokens) == 0 {
		return parsedLaunchOptions{}, nil
	}

	cmdIdx := -1
	for i, tok := range tokens {
		if tok == "%command%" {
			cmdIdx = i
			break
		}
	}

	var pre, post []string
	if cmdIdx >= 0 {
		pre = tokens[:cmdIdx]
		post = tokens[cmdIdx+1:]
	} else {
		pre = tokens
	}

	var res parsedLaunchOptions
	parsingEnvs := true
	for _, tok := range pre {
		if parsingEnvs {
			if k, v, ok := splitEnvAssign(tok); ok {
				res.Envs = append(res.Envs, envPair{Key: k, Value: v})
				continue
			}
			parsingEnvs = false
		}
		if cmdIdx < 0 && strings.HasPrefix(tok, "-") && len(res.WrapperCmd) == 0 {
			// Without %command%, flag tokens are treated as trailing game arguments.
			res.TrailingArg = append(res.TrailingArg, tok)
			continue
		}
		res.WrapperCmd = append(res.WrapperCmd, tok)
	}
	res.TrailingArg = append(res.TrailingArg, post...)
	return res, nil
}

func splitEnvAssign(tok string) (key, val string, ok bool) {
	eq := strings.IndexByte(tok, '=')
	if eq <= 0 {
		return "", "", false
	}
	k := tok[:eq]
	for i := 0; i < len(k); i++ {
		c := k[i]
		valid := (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || c == '_' || (i > 0 && c >= '0' && c <= '9')
		if !valid {
			return "", "", false
		}
	}
	return k, tok[eq+1:], true
}

// FormatShellCommand renders a CommandSpec as a copyable POSIX shell command.
func FormatShellCommand(spec CommandSpec) string {
	var parts []string
	for _, kv := range spec.Env {
		if idx := strings.IndexByte(kv, '='); idx > 0 {
			parts = append(parts, kv[:idx]+"="+ShellQuote(kv[idx+1:]))
		}
	}
	parts = append(parts, ShellQuote(spec.Binary))
	for _, a := range spec.Args {
		parts = append(parts, ShellQuote(a))
	}
	cmd := strings.Join(parts, " ")
	if wd := strings.TrimSpace(spec.WorkDir); wd != "" {
		return "cd " + ShellQuote(wd) + " && " + cmd
	}
	return cmd
}

// ShellQuote quotes s for safe POSIX shell copy-paste if it contains special characters.
func ShellQuote(s string) string {
	if s == "" {
		return "''"
	}
	safe := true
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') ||
			c == '/' || c == '.' || c == '_' || c == '-' || c == ':' || c == '=' || c == ',') {
			safe = false
			break
		}
	}
	if safe {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// SplitArgs parses a shell-style argument string supporting single/double quotes and backslash escapes.
func SplitArgs(raw string) ([]string, error) {
	var args []string
	var cur strings.Builder
	inToken := false
	inSingle := false
	inDouble := false
	escaped := false

	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if escaped {
			cur.WriteByte(c)
			escaped = false
			inToken = true
			continue
		}
		if inSingle {
			if c == '\'' {
				inSingle = false
			} else {
				cur.WriteByte(c)
			}
			inToken = true
			continue
		}
		if inDouble {
			switch c {
			case '"':
				inDouble = false
			case '\\':
				escaped = true
			default:
				cur.WriteByte(c)
			}
			inToken = true
			continue
		}
		switch c {
		case ' ', '\t', '\n', '\r':
			if inToken {
				args = append(args, cur.String())
				cur.Reset()
				inToken = false
			}
		case '\'':
			inSingle = true
			inToken = true
		case '"':
			inDouble = true
			inToken = true
		case '\\':
			escaped = true
			inToken = true
		default:
			cur.WriteByte(c)
			inToken = true
		}
	}
	if escaped {
		return nil, fmt.Errorf("末尾存在未完成的转义字符 '\\'")
	}
	if inSingle {
		return nil, fmt.Errorf("存在未闭合的单引号 '")
	}
	if inDouble {
		return nil, fmt.Errorf("存在未闭合的双引号 \"")
	}
	if inToken {
		args = append(args, cur.String())
	}
	return args, nil
}
