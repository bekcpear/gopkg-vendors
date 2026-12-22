{
  description = "libdns-gigahost — libdns provider for the Gigahost DNS API";

  # Inputs are tack pins (.tack/pins.toml); `tack update` moves them. These are
  # placeholders so plain flakes can `follows` them (manic-systems/tack#260).
  inputs = {
    # garnix rejects file:///dev/null.
    empty = {
      url = "file+https://raw.githubusercontent.com/NixOS/nixpkgs/619c39f6eac5d1ed6b8f073a9414baf7034b2356/nixos/tests/empty-file";
      flake = false;
    };
    nixpkgs.follows = "empty";
    go.follows = "empty";
    flake-utils.follows = "empty";
  };

  outputs =
    args:
    let
      inputs = (import ./.tack) {
        overrides = args.tackOverrides or { };
        flakeInputs = args;
      };
      inherit (inputs) nixpkgs flake-utils kranix;
      kn = kranix.lib;
    in
    # eachDefaultSystem still lists x86_64-darwin, which nixpkgs 26.11 dropped:
    # evaluating any output for it throws.
    flake-utils.lib.eachSystem [ "x86_64-linux" "aarch64-linux" "aarch64-darwin" ] (
      system:
      let
        pkgs = nixpkgs.legacyPackages.${system};
        common = {
          inherit pkgs;
          root = ./.;
          pname = "libdns-gigahost";
          vendorHash = "sha256-GASbGu0TMcAnDInn72kL23Ewlv6gGPpQpTz7D0vjdbI=";
          # go.dev's newest Go; nixpkgs lags it.
          goSource = inputs.go;
        };
        tools = kn.goDevTools common;
      in
      {
        formatter = kn.formatter common;
        devShells.default = pkgs.mkShell {
          packages = [
            tools.go
            tools.gopls
            tools.golangci-lint
            tools.gofumpt
            (kn.formatter common)
            tools.govulncheck
          ];
          shellHook = ''
            # Never fetch a toolchain: a go.mod ahead of the pinned Go must be a
            # loud error, not a silent download from go.dev outside the store.
            export GOTOOLCHAIN=local
          '';
        };
        checks = {
          build = kn.goBuild common;
          gotest = kn.goTest (common // { goRace = true; });
          golangci-lint = kn.goLint common;
          formatting = kn.goFormat common;
        };
      }
    );
}
