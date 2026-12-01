package sandbox

import "path/filepath"

func buildSandboxBwrapArgs(game Target, ctx HostContext, isAux bool, workDir string, envPairs []envPair, extraBwrap, runArgs []string) []string {
	level := game.Sandbox.EffectiveLevel()
	var args []string
	args = append(args, "--proc", "/proc")

	if level == LevelStrict {
		args = append(args,
			"--dev", "/dev",
			"--dev-bind-try", "/dev/dri", "/dev/dri",
			"--dev-bind-try", "/dev/snd", "/dev/snd",
			"--dev-bind-try", "/dev/input", "/dev/input",
			"--dev-bind-try", "/dev/ntsync", "/dev/ntsync",
		)
		for _, pattern := range []string{"/dev/nvidia*", "/dev/hidraw*"} {
			if matches, err := filepath.Glob(pattern); err == nil {
				for _, dev := range matches {
					args = append(args, "--dev-bind-try", dev, dev)
				}
			}
		}
	} else {
		args = append(args, "--dev-bind", "/dev", "/dev")
	}

	args = append(args, "--ro-bind-try", "/sys", "/sys")

	var sysDirs []string
	if level == LevelStrict {
		sysDirs = []string{
			"/usr",
			"/bin",
			"/lib",
			"/lib64",
			"/etc",
			"/nix",
			"/run/opengl-driver",
			"/run/opengl-driver-32",
			"/run/current-system",
			"/run/systemd/resolve",
			"/run/udev",
		}
	} else {
		sysDirs = []string{
			"/usr",
			"/bin",
			"/lib",
			"/lib64",
			"/etc",
			"/nix",
			"/opt",
			"/run",
		}
	}
	for _, sysDir := range sysDirs {
		args = append(args, "--ro-bind-try", sysDir, sysDir)
	}

	if ctx.XDGRuntimeDir != "" {
		if level == LevelRelaxed {
			args = append(args, "--bind-try", ctx.XDGRuntimeDir, ctx.XDGRuntimeDir)
		} else {
			// Mask host runtime dir (important when /run is bound) and expose display/audio sockets only.
			args = append(args, "--tmpfs", ctx.XDGRuntimeDir)
			if ctx.WaylandDisplay != "" {
				wlSocket := ctx.WaylandDisplay
				if !filepath.IsAbs(wlSocket) {
					wlSocket = filepath.Join(ctx.XDGRuntimeDir, wlSocket)
				}
				args = append(args, "--bind-try", wlSocket, wlSocket)
			}
			for _, sub := range []string{"pipewire-0", "pulse"} {
				p := filepath.Join(ctx.XDGRuntimeDir, sub)
				args = append(args, "--bind-try", p, p)
			}
		}
	}

	args = append(args,
		"--tmpfs", "/tmp",
		"--bind-try", "/tmp/.X11-unix", "/tmp/.X11-unix",
	)

	if ctx.XAuthority != "" {
		args = append(args, "--ro-bind-try", ctx.XAuthority, ctx.XAuthority)
	}

	if ctx.Home != "" {
		args = append(args, "--tmpfs", ctx.Home)
		xauth := filepath.Join(ctx.Home, ".Xauthority")
		nixProfile := filepath.Join(ctx.Home, ".nix-profile")
		hmNixProfile := filepath.Join(ctx.Home, ".local", "state", "nix", "profile")
		args = append(args,
			"--ro-bind-try", xauth, xauth,
			"--ro-bind-try", nixProfile, nixProfile,
			"--ro-bind-try", hmNixProfile, hmNixProfile,
		)
		if game.MangoHud.Enabled {
			mangoHudCfg := filepath.Join(ctx.Home, ".config", "MangoHud")
			args = append(args, "--ro-bind-try", mangoHudCfg, mangoHudCfg)
		}
	}

	if gameMountDir := EffectiveGameMountDir(game); gameMountDir != "" {
		args = append(args, "--bind", gameMountDir, gameMountDir)
	}
	args = append(args, "--bind", game.PrefixPath, game.PrefixPath)
	args = append(args, "--ro-bind", game.ProtonPath, game.ProtonPath)

	if ctx.XDGCacheHome != "" && ctx.CocoCacheDir != "" {
		args = append(args, "--bind-try", ctx.CocoCacheDir, ctx.XDGCacheHome)
	}

	umuDataDir := filepath.Join(ctx.XDGDataHome, "umu")
	args = append(args, "--bind-try", umuDataDir, umuDataDir)

	if len(extraBwrap) > 0 {
		args = append(args, extraBwrap...)
	}

	if workDir != "" {
		args = append(args, "--chdir", workDir)
	}

	// Strip launcher-level GitHub credentials so isolated games cannot read them.
	args = append(args,
		"--unsetenv", "GITHUB_TOKEN",
		"--unsetenv", "GH_TOKEN",
	)
	if level != LevelRelaxed {
		// Prevent nested sandboxes (e.g. pressure-vessel/steamrt) from trying to bind
		// masked host session sockets from XDG_RUNTIME_DIR.
		args = append(args,
			"--unsetenv", "DBUS_SESSION_BUS_ADDRESS",
			"--unsetenv", "AT_SPI_BUS_ADDRESS",
		)
	}

	for _, kv := range envPairs {
		args = append(args, "--setenv", kv.Key, kv.Value)
	}

	if !isAux && game.MangoHud.Enabled {
		args = append(args, ctx.MangoHudBin)
	}
	args = append(args, ctx.UmuBin)
	args = append(args, runArgs...)
	return args
}
