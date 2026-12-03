{
  description = "Coco - Lightweight umu-launcher game launcher with bubblewrap sandboxing built with mygo";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixpkgs-unstable";
  };

  outputs = { self, nixpkgs }:
    let
      systems = [ "x86_64-linux" "aarch64-linux" ];
      forAllSystems = f: nixpkgs.lib.genAttrs systems (system:
        let
          pkgs = nixpkgs.legacyPackages.${system};
          runtimePath = pkgs.lib.makeLibraryPath (with pkgs; [
            gtk3
            glib
            gdk-pixbuf
            cairo
            pango
            libepoxy
            libGL
            libglvnd
            libx11
            libxcursor
            libxi
            libxrandr
            wayland
            libxkbcommon
          ]);
          gsettingsDataDirs = pkgs.lib.concatStringsSep ":" [
            "${pkgs.gsettings-desktop-schemas}/share/gsettings-schemas/${pkgs.gsettings-desktop-schemas.name}"
            "${pkgs.gtk3}/share/gsettings-schemas/${pkgs.gtk3.name}"
            "${pkgs.adwaita-icon-theme}/share"
            "${pkgs.hicolor-icon-theme}/share"
            "${pkgs.shared-mime-info}/share"
          ];
        in
        f { inherit pkgs runtimePath gsettingsDataDirs; });
    in
    {
      devShells = forAllSystems ({ pkgs, runtimePath, gsettingsDataDirs }: {
        default = pkgs.mkShell {
          packages = with pkgs; [
            go
            gopls
            umu-launcher
            bubblewrap
            mangohud
            xz
            pkg-config
            makeWrapper
            gtk3
            gsettings-desktop-schemas
            adwaita-icon-theme
            hicolor-icon-theme
            shared-mime-info
          ];

          CGO_ENABLED = "0";
          GOFLAGS = "-ldflags=-r=${runtimePath}";

          shellHook = ''
            export XDG_DATA_DIRS="${gsettingsDataDirs}:''${XDG_DATA_DIRS:-/usr/local/share:/usr/share}"
          '';
        };
      });

      packages = forAllSystems ({ pkgs, runtimePath, gsettingsDataDirs }:
        let
          version = "0.1.1";
          desktopItem = pkgs.makeDesktopItem {
            name = "coco-launcher";
            desktopName = "Coco";
            comment = "Lightweight umu-launcher game launcher with bubblewrap sandboxing";
            exec = "coco-launcher";
            icon = "coco-launcher";
            categories = [ "Game" ];
            startupWMClass = "coco-launcher";
          };
        in
        {
          default = pkgs.buildGoModule {
            pname = "coco-launcher";
            inherit version;
            src = ./.;
            subPackages = [ "cmd/coco-launcher" ];
            ldflags = [ "-s" "-w" "-r=${runtimePath}" "-X coco-launcher/internal/app.Version=${version}" ];
            dontPatchELF = true;
            env.CGO_ENABLED = "0";
            vendorHash = "sha256-tI0b0k9ZFe0XkXTCQb/D2OfnCDekhcdroDTRGFahrjE=";

            nativeBuildInputs = [ pkgs.makeWrapper ];

            postInstall = ''
              mkdir -p $out/libexec
              mv $out/bin/coco-launcher $out/libexec/coco-launcher
              makeWrapper $out/libexec/coco-launcher $out/bin/coco-launcher \
                --prefix PATH : ${pkgs.lib.makeBinPath [ pkgs.umu-launcher pkgs.bubblewrap pkgs.mangohud pkgs.xz ]} \
                --prefix XDG_DATA_DIRS : ${pkgs.lib.escapeShellArg gsettingsDataDirs}

              install -Dm644 ${./assets/coco-launcher.png} \
                $out/share/icons/hicolor/256x256/apps/coco-launcher.png
              install -Dm644 ${desktopItem}/share/applications/coco-launcher.desktop \
                $out/share/applications/coco-launcher.desktop
            '';
          };
        });

      apps = forAllSystems ({ pkgs, ... }: {
        default = {
          type = "app";
          program = "${self.packages.${pkgs.stdenv.hostPlatform.system}.default}/bin/coco-launcher";
        };
      });
    };
}
