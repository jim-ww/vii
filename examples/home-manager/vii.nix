# programs.vii from vii's flake: add the input
#
#   vii.url = "github:jim-ww/vii";
#
# and inputs.vii.homeManagerModules.default to your home-manager modules.
{ pkgs, ... }:
{
  programs.vii = {
    enable = true;

    # Settings apply over a package's Go defaults: attribute names are Go
    # field names (any case), sets merge, null turns a part off.
    options.settings.tabMarker = "›";

    languages = {
      go = {
        enable = true;
        settings = {
          lint = null; # no golangci-lint
          lsp.settings.gopls.staticcheck = false;
        };
      };
      typescript.enable = true;
      web.enable = true;
      nix.enable = true;
      python.enable = true;
    };

    git.enable = true;
    pick.enable = true;
    session.enable = true;
    autoreload.enable = true;
    comment.enable = true;
    pairs.enable = true;
    surround.enable = true;

    extras = {
      statusline.enable = true;
      yankflash.enable = true;
      run = {
        enable = true;
        settings.commands."\\" = {
          args = [
            "lf"
            "-selection-path=/dev/stdout"
            "{file}"
          ];
          open = true;
        };
      };
    };
    extraPackages = [ pkgs.lf ];

    keys.normal = {
      "<C-j>" = "window-next";
      "<C-k>" = "window-prev";
      "<Space>?" = ":keys";
    };

    # Go for anything else: files in package main that append to
    # `packages` from an init function.
    # extraGo = [ ./mine.go ];
  };
}
