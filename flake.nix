{
  description = "vii, a modal terminal editor configured in Go";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";

  outputs =
    { self, nixpkgs }:
    let
      systems = [
        "x86_64-linux"
        "aarch64-linux"
        "x86_64-darwin"
        "aarch64-darwin"
      ];
      forAll = f: nixpkgs.lib.genAttrs systems (s: f nixpkgs.legacyPackages.${s});
      vendorHash = "sha256-SkrV+LXlABcRUunGezA7EhPRGAoVCk2FkUliuWmHRzs=";
    in
    {
      # lib.<system>.build/wrap/cache for building your own configuration.
      lib = forAll (pkgs: import ./nix/build.nix { inherit pkgs vendorHash; });
      packages = forAll (pkgs: {
        default = self.lib.${pkgs.stdenv.hostPlatform.system}.minimal;
      });
      homeManagerModules.default = import ./nix/home-manager.nix self;
    };
}
