package main

import (
	"fmt"
	"os"
	"strings"

	"coco-launcher/internal/app"
	"coco-launcher/internal/applog"
	"coco-launcher/internal/config"
	"coco-launcher/internal/desktop"
	"coco-launcher/internal/sandbox"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	store, err := config.NewStore("")
	if err != nil {
		fmt.Fprintf(os.Stderr, "coco-launcher: %v\n", err)
		return 1
	}
	cfg, err := store.LoadConfig()
	if err != nil {
		fmt.Fprintf(os.Stderr, "coco-launcher: %v\n", err)
		return 1
	}
	games, err := store.LoadGames()
	if err != nil {
		fmt.Fprintf(os.Stderr, "coco-launcher: %v\n", err)
		return 1
	}
	config.SortGames(games, cfg.GameSort)

	if len(args) == 0 {
		applog.Infof("cli", "launching GUI")
		return runGUI(store, cfg, games, "")
	}

	switch args[0] {
	case "run":
		game, code := requireGameArg(args, games, "usage: coco-launcher run <game-id-or-name>")
		if code != 0 {
			return code
		}
		applog.Infof("cli", "launching GUI for game %q (%s)", game.Name, game.ID)
		return runGUI(store, cfg, games, game.ID)

	case "cmd":
		game, code := requireGameArg(args, games, "usage: coco-launcher cmd <game-id-or-name>")
		if code != 0 {
			return code
		}
		ctx, err := sandbox.ResolveHostContext(sandbox.HostContext{})
		if err != nil {
			fmt.Fprintf(os.Stderr, "coco-launcher: %v\n", err)
			return 1
		}
		spec, err := sandbox.BuildCommand(game.SandboxTarget(), ctx)
		if err != nil {
			fmt.Fprintf(os.Stderr, "coco-launcher: %v\n", err)
			return 1
		}
		fmt.Println(sandbox.FormatShellCommand(spec))
		return 0

	case "list":
		if len(games) == 0 {
			fmt.Println("No games configured.")
			return 0
		}
		for _, g := range games {
			mode := "direct"
			if g.Sandbox.Enabled {
				mode = "sandbox"
			}
			fmt.Printf("%-18s %-20s [%s] (%s) %s\n", g.ID, g.Name, mode, formatPlayTimeCLI(g.PlayTimeSeconds), g.ExePath)
		}
		return 0

	case "export-desktop":
		game, code := requireGameArg(args, games, "usage: coco-launcher export-desktop <game-id-or-name>")
		if code != 0 {
			return code
		}
		outPath, err := desktop.ExportToApplications(game)
		if err != nil {
			fmt.Fprintf(os.Stderr, "coco-launcher: %v\n", err)
			return 1
		}
		fmt.Println(outPath)
		return 0

	case "-h", "--help", "help":
		printUsage()
		return 0

	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", args[0])
		printUsage()
		return 2
	}
}

func runGUI(store *config.Store, cfg config.AppConfig, games []config.Game, launchGameID string) int {
	uiApp := app.New(store, cfg, games, launchGameID)
	if err := uiApp.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "coco-launcher: %v\n", err)
		return 1
	}
	return 0
}

func requireGameArg(args []string, games []config.Game, usage string) (config.Game, int) {
	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, usage)
		return config.Game{}, 2
	}
	query := strings.Join(args[1:], " ")
	game, ok := config.FindGame(games, query)
	if !ok {
		fmt.Fprintf(os.Stderr, "coco-launcher: game %q not found\n", query)
		return config.Game{}, 1
	}
	return game, 0
}

func formatPlayTimeCLI(seconds int64) string {
	if seconds <= 0 {
		return "never"
	}
	if seconds < 60 {
		return "<1m"
	}
	mins := seconds / 60
	if mins < 60 {
		return fmt.Sprintf("%dm", mins)
	}
	hours := mins / 60
	remMins := mins % 60
	if remMins == 0 {
		return fmt.Sprintf("%dh", hours)
	}
	return fmt.Sprintf("%dh%dm", hours, remMins)
}

func printUsage() {
	fmt.Print(`Coco (coco-launcher) - Lightweight umu-launcher GUI & CLI with bubblewrap sandboxing

Usage:
  coco-launcher                              Launch Coco native GUI
  coco-launcher list                         List configured games
  coco-launcher run <game-id-or-name>        Launch Coco GUI and start a configured game
  coco-launcher cmd <game-id-or-name>        Print the resolved launch command
  coco-launcher export-desktop <id-or-name>  Export a .desktop shortcut to ~/.local/share/applications
`)
}
