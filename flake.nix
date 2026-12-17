{
  description = "Fast terminal client for YRDSB TeachAssist";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
  };

  outputs =
    { self, nixpkgs }:
    let
      supportedSystems = [
        "x86_64-linux"
        "aarch64-linux"
      ];

      forAllSystems =
        f:
        nixpkgs.lib.genAttrs supportedSystems (
          system:
          f {
            inherit system;
            pkgs = nixpkgs.legacyPackages.${system};
          }
        );

      mkPackage =
        {
          lib,
          buildGoModule,
        }:
        let
          version = "0.1.0";
        in
        buildGoModule {
          pname = "tui-assist";
          inherit version;

          src = lib.cleanSource ./.;
          subPackages = [ "cmd/tui-assist" ];

          vendorHash = "sha256-1FjqhU1cCdx/UKpsp22ZiGEe41KPInbpw1G2/rkadW8=";

          env.CGO_ENABLED = 0;

          ldflags = [
            "-s"
            "-w"
            "-X main.version=${version}"
          ];

          meta = {
            description = "Fast terminal client for YRDSB TeachAssist";
            homepage = "https://github.com/nathankaran/tui-assist";
            mainProgram = "tui-assist";
            platforms = supportedSystems;
          };
        };
    in
    {
      packages = forAllSystems (
        { pkgs, ... }:
        let
          tui-assist = pkgs.callPackage mkPackage { };
        in
        {
          inherit tui-assist;
          default = tui-assist;
        }
      );

      apps = forAllSystems (
        { system, pkgs, ... }:
        let
          tui-assist = {
            type = "app";
            program = pkgs.lib.getExe self.packages.${system}.tui-assist;
          };
        in
        {
          inherit tui-assist;
          default = tui-assist;
        }
      );

      overlays.default = final: _prev: {
        tui-assist = final.callPackage mkPackage { };
      };

      devShells = forAllSystems (
        { pkgs, ... }:
        {
          default = pkgs.mkShell {
            packages = with pkgs; [
              go
              gopls
            ];
          };
        }
      );
    };
}
