# Coco (coco-launcher)

Linux 下的轻量化 Windows 游戏启动器，基于 `umu-launcher` 与 `bubblewrap` 沙盒隔离，使用 Go 与 [MyGo](https://github.com/egoist/mygo) 构建。

![Coco 主界面](docs/screenshot.png)

## 主要特性

- 基于 `umu-launcher` 管理与启动 Windows 游戏，支持自定义 Proton、Wine 前缀、启动参数、`GAMEID` 与 MangoHud
- 内置 `bubblewrap` 沙盒隔离，可按游戏配置隔离级别与额外目录挂载
- 内置 Proton 管理，支持扫描本地目录以及在线下载/更新 DW-Proton 与 GE-Proton
- 支持游玩时长统计、Wine 前缀工具快捷启动以及导出 `.desktop` 桌面快捷方式
- 提供命令行支持（`list`、`run`、`cmd`、`export-desktop`）

## NixOS 安装

项目提供了 Nix Flake（支持 `x86_64-linux` 与 `aarch64-linux`）。

### 在 NixOS 系统配置中安装

在系统的 `flake.nix` 中添加输入并将其加入 `environment.systemPackages`：

```nix
{
  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    coco-launcher.url = "github:BaoPaper/coco-launcher";
    # 可选：跟随系统 nixpkgs
    # coco-launcher.inputs.nixpkgs.follows = "nixpkgs";
  };

  outputs = { self, nixpkgs, coco-launcher, ... }: {
    nixosConfigurations.<your-hostname> = nixpkgs.lib.nixosSystem {
      system = "x86_64-linux";
      modules = [
        ({ pkgs, ... }: {
          environment.systemPackages = [
            coco-launcher.packages.${pkgs.stdenv.hostPlatform.system}.default
          ];
        })
      ];
    };
  };
}
```

也可以直接试用或通过 `nix profile` 安装：

```bash
# 直接运行
nix run github:BaoPaper/coco-launcher

# 安装到当前用户 profile
nix profile install github:BaoPaper/coco-launcher
```
