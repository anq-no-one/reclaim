package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode"
)

var version = "dev"

const usage = `usage: reclaim [command]
  (no command)              open the menu
  scan                      show what takes space
  suggest [--agent name]    ask your agent CLI for cleanup rules and approve them
  run [--dry-run]           apply approved rules
  schedule on|off           run every day
  history                   what was freed and how fast it grows back
  update                    install the latest release
  version                   show the version`

func human(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.0f MB", float64(n)/(1<<20))
	}
	return fmt.Sprintf("%d KB", n>>10)
}

func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return '?'
	}, s)
}

func section(out io.Writer, title string, entries []Entry) {
	if len(entries) > 0 {
		fmt.Fprintln(out, "\n"+title)
	}
	for _, e := range entries {
		fmt.Fprintf(out, "  %8s  %4dd idle  %s\n", human(e.Size), e.IdleDays, printable(e.Path))
	}
}

func printScan(out io.Writer, home string) {
	r := scan(home)
	fmt.Fprintf(out, "Home uses %s, %s free on disk\n", human(r.Total), human(r.FreeBytes))
	section(out, "Largest directories", largest(r.Dirs, 20, 0))
	section(out, "Build artifacts", r.Artifacts)
	section(out, "Caches", r.Caches)
	fmt.Fprintf(out, "\nNot scanned: ~/%s. Unreadable: %d\n", strings.Join(unscanned, ", ~/"), r.Skipped)
}

func propose(home string, a agent) (Proposal, error) {
	prompt, err := buildPrompt(home, scan(home))
	if err != nil {
		return Proposal{}, err
	}
	answer, err := a.ask(prompt)
	if err != nil {
		return Proposal{}, err
	}
	return parseProposal(answer)
}

func suggest(home, name string) error {
	a, err := pickAgent(name)
	if err != nil {
		return err
	}
	if !a.verified {
		fmt.Printf("Warning: it is not verified that %s cannot read your files during this call.\n", a.name)
	}
	fmt.Printf("Scanning, then asking %s. It receives folder paths and sizes.\n", a.name)
	proposal, err := propose(home, a)
	if err != nil {
		return err
	}
	input := bufio.NewReader(os.Stdin)
	for _, r := range proposal.Rules {
		fmt.Printf("\n%s (min age %dd)\n  %s\n", printable(r.key()), r.MinAgeDays, printable(r.Reason))
		preview, err := describe(home, r)
		if err != nil {
			fmt.Println("  rejected:", printable(err.Error()))
			continue
		}
		fmt.Print(preview, "Approve for daily cleanup? [y/N] ")
		reply, _ := input.ReadString('\n')
		if strings.EqualFold(strings.TrimSpace(reply), "y") {
			if err := saveRule(home, r); err != nil {
				return err
			}
		}
	}
	if len(proposal.Manual) > 0 {
		fmt.Println("\nCheck by hand (never automated):")
	}
	for _, m := range proposal.Manual {
		fmt.Printf("  %s: %s\n", printable(m.Path), printable(m.Reason))
	}
	return nil
}

func dispatch(home string, args []string) error {
	if len(args) == 0 {
		if info, err := os.Stdin.Stat(); err == nil && info.Mode()&os.ModeCharDevice != 0 {
			return menu(home)
		}
		return errors.New(usage)
	}
	command, rest := args[0], args[1:]
	flags := flag.NewFlagSet(command, flag.ExitOnError)
	switch command {
	case "scan":
		printScan(os.Stdout, home)
		return nil
	case "suggest":
		name := flags.String("agent", "", "claude, cursor, codex or copilot")
		flags.Parse(rest)
		return suggest(home, *name)
	case "run":
		dryRun := flags.Bool("dry-run", false, "only show what would be deleted")
		autoUpdate := flags.Bool("update", false, "install a newer release afterwards")
		flags.Parse(rest)
		err := runRules(os.Stdout, home, *dryRun)
		if *autoUpdate && !*dryRun {
			err = errors.Join(err, update(os.Stdout))
		}
		return err
	case "schedule":
		switch strings.Join(rest, " ") {
		case "on":
			return scheduleOn(home, true)
		case "on --no-update":
			return scheduleOn(home, false)
		case "off":
			return scheduleOff(home)
		}
		return errors.New("usage: reclaim schedule on [--no-update] | off")
	case "history":
		return printHistory(os.Stdout, home)
	case "update":
		return update(os.Stdout)
	case "version":
		fmt.Println(version)
		return nil
	}
	return errors.New(usage)
}

func main() {
	home, err := os.UserHomeDir()
	if err == nil {
		err = dispatch(home, os.Args[1:])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
