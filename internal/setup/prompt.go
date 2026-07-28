// Package setup implements the interactive wizard behind "solarmac setup".
// It asks a handful of questions and writes a commented configuration file, so that
// entity IDs, regular expressions and emoji thresholds never have to be typed by hand.
package setup

import (
	"bufio"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// Prompter asks questions on a writer and reads answers from a reader.
// Injecting both makes the wizard scriptable in tests.
type Prompter struct {
	in  *bufio.Scanner
	out io.Writer
}

// NewPrompter returns a Prompter reading from in and writing to out.
func NewPrompter(in io.Reader, out io.Writer) *Prompter {
	return &Prompter{
		in:  bufio.NewScanner(in),
		out: out,
	}
}

// Section prints a heading to separate the steps of the wizard.
func (p *Prompter) Section(title string) {
	fmt.Fprintf(p.out, "\n%s\n%s\n", title, strings.Repeat("─", len([]rune(title))))
}

// Print writes an informational line.
func (p *Prompter) Print(format string, args ...any) {
	fmt.Fprintf(p.out, format+"\n", args...)
}

// Text asks a question and returns the answer, or def when the answer is empty.
func (p *Prompter) Text(question, def string) (string, error) {
	if def != "" {
		return p.ask(fmt.Sprintf("%s [%s]: ", question, def), def)
	}
	return p.ask(question+": ", "")
}

// Required asks until a non-empty answer is given.
func (p *Prompter) Required(question string) (string, error) {
	for {
		answer, err := p.ask(question+": ", "")
		if err != nil {
			return "", err
		}
		if answer != "" {
			return answer, nil
		}

		p.Print("  An answer is required.")
	}
}

// Int asks for a non-negative whole number, re-asking until the answer parses.
func (p *Prompter) Int(question string, def int) (int, error) {
	for {
		answer, err := p.Text(question, strconv.Itoa(def))
		if err != nil {
			return 0, err
		}

		value, err := strconv.Atoi(answer)
		if err != nil || value < 0 {
			p.Print("  Please enter a whole number.")
			continue
		}

		return value, nil
	}
}

// Float asks for a number, re-asking until the answer parses. A decimal comma is
// accepted, because a German keyboard layout makes it the natural separator to type.
func (p *Prompter) Float(question string, def float64) (float64, error) {
	for {
		answer, err := p.Text(question, trimFloat(def))
		if err != nil {
			return 0, err
		}

		value, err := strconv.ParseFloat(strings.ReplaceAll(answer, ",", "."), 64)
		if err != nil {
			p.Print("  Please enter a number.")
			continue
		}

		return value, nil
	}
}

// Confirm asks a yes/no question. An empty answer keeps def.
func (p *Prompter) Confirm(question string, def bool) (bool, error) {
	hint := "[y/N]"
	if def {
		hint = "[Y/n]"
	}

	for {
		answer, err := p.ask(fmt.Sprintf("%s %s: ", question, hint), "")
		if err != nil {
			return false, err
		}

		switch strings.ToLower(answer) {
		case "":
			return def, nil
		case "y", "yes":
			return true, nil
		case "n", "no":
			return false, nil
		}

		p.Print("  Please answer y or n.")
	}
}

// Choose prints a numbered list and returns the index of the chosen option.
// An empty answer selects def.
func (p *Prompter) Choose(question string, options []string, def int) (int, error) {
	for {
		p.list(options)

		answer, err := p.Text(question, strconv.Itoa(def+1))
		if err != nil {
			return 0, err
		}

		choice, err := strconv.Atoi(answer)
		if err != nil || choice < 1 || choice > len(options) {
			p.Print("  Please enter a number between 1 and %d.", len(options))
			continue
		}

		return choice - 1, nil
	}
}

// MultiChoose prints a numbered list and returns the indexes of all chosen options.
// Answers may separate numbers by commas, spaces or both. Selection order is kept so
// the caller can honour the order the user asked for; an empty answer selects nothing.
func (p *Prompter) MultiChoose(question string, options []string) ([]int, error) {
	for {
		p.list(options)

		answer, err := p.ask(fmt.Sprintf("%s (e.g. 1,3 — empty for none): ", question), "")
		if err != nil {
			return nil, err
		}
		if answer == "" {
			return nil, nil
		}

		indexes, ok := parseSelection(answer, len(options))
		if !ok {
			p.Print("  Please enter numbers between 1 and %d, separated by commas.", len(options))
			continue
		}

		return indexes, nil
	}
}

// list prints the options as a numbered list.
func (p *Prompter) list(options []string) {
	for i, option := range options {
		fmt.Fprintf(p.out, "  %2d) %s\n", i+1, option)
	}
}

// ask writes the prompt and reads one line. It returns def for an empty line and fails
// when input ends, so a non-interactive invocation aborts instead of looping forever.
func (p *Prompter) ask(prompt, def string) (string, error) {
	fmt.Fprint(p.out, prompt)

	if !p.in.Scan() {
		if err := p.in.Err(); err != nil {
			return "", fmt.Errorf("read answer: %w", err)
		}
		return "", fmt.Errorf("input ended while waiting for an answer")
	}

	answer := strings.TrimSpace(p.in.Text())
	if answer == "" {
		return def, nil
	}

	return answer, nil
}

// parseSelection converts "1,3" or "1 3" into zero-based indexes, dropping duplicates.
// It reports false when any entry is not a number within range.
func parseSelection(answer string, max int) ([]int, bool) {
	fields := strings.FieldsFunc(answer, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t'
	})

	var indexes []int
	seen := make(map[int]bool, len(fields))

	for _, field := range fields {
		choice, err := strconv.Atoi(strings.TrimSpace(field))
		if err != nil || choice < 1 || choice > max {
			return nil, false
		}
		if seen[choice] {
			continue
		}

		seen[choice] = true
		indexes = append(indexes, choice-1)
	}

	return indexes, true
}

// trimFloat renders a default float without trailing zeros.
func trimFloat(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}
