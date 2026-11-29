package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	"coco-launcher/internal/app"
	"coco-launcher/internal/config"
	"coco-launcher/internal/desktop"
	"coco-launcher/internal/runner"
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

	if len(args) == 0 {
		uiApp := app.New(store, cfg, games)
		if err := uiApp.Run(); err != nil {
			fmt.Fprintf(os.Stderr, "coco-launcher: %v\n", err)
			return 1
		}
		return 0
	}

	switch args[0] {
	case "run":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "usage: coco-launcher run <game-id-or-name>")
			return 2
		}
		game, ok := config.FindGame(games, strings.Join(args[1:], " "))
		if !ok {
			fmt.Fprintf(os.Stderr, "coco-launcher: game %q not found\n", strings.Join(args[1:], " "))
			return 1
		}
		code, elapsed, runErr := runner.RunForeground(game)
		updatePlayStats(store, games, game.ID, elapsed)
		if runErr != nil && code == 0 {
			code = 1
		}
		if runErr != nil {
			fmt.Fprintf(os.Stderr, "coco-launcher: %v\n", runErr)
		}
		return code

	case "cmd":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "usage: coco-launcher cmd <game-id-or-name>")
			return 2
		}
		game, ok := config.FindGame(games, strings.Join(args[1:], " "))
		if !ok {
			fmt.Fprintf(os.Stderr, "coco-launcher: game %q not found\n", strings.Join(args[1:], " "))
			return 1
		}
		ctx, err := sandbox.ResolveHostContext(sandbox.HostContext{})
		if err != nil {
			fmt.Fprintf(os.Stderr, "coco-launcher: %v\n", err)
			return 1
		}
		spec, err := sandbox.BuildCommand(game, ctx)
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
				mode = "bwrap"
			}
			fmt.Printf("%-18s %-20s [%s] (%s) %s\n", g.ID, g.Name, mode, config.FormatPlayTime(g.PlayTimeSeconds), g.ExePath)
		}
		return 0

	case "export-desktop":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "usage: coco-launcher export-desktop <game-id-or-name>")
			return 2
		}
		game, ok := config.FindGame(games, strings.Join(args[1:], " "))
		if !ok {
			fmt.Fprintf(os.Stderr, "coco-launcher: game %q not found\n", strings.Join(args[1:], " "))
			return 1
		}
		outPath, err := desktop.ExportToApplications(game, desktop.ResolveLauncherBinary())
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

func updatePlayStats(store *config.Store, games []config.Game, gameID string, elapsedSeconds int64) {
	now := time.Now()
	for i := range games {
		if games[i].ID == gameID {
			games[i].LastPlayedAt = now
			if elapsedSeconds > 0 {
				games[i].PlayTimeSeconds += elapsedSeconds
			}
			_ = store.SaveGames(games)
			return
		}
	}
}

func printUsage() {
	fmt.Print(`Coco (coco-launcher) - Lightweight umu-launcher GUI & CLI with bubblewrap sandboxing

Usage:
  coco-launcher                              Launch Coco native GUI
  coco-launcher list                         List configured games
  coco-launcher run <game-id-or-name>        Run a configured game directly
  coco-launcher cmd <game-id-or-name>        Print the resolved launch command
  coco-launcher export-desktop <id-or-name>  Export a .desktop shortcut to ~/.local/share/applications
`)
}
