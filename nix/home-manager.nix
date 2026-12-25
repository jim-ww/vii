# programs.vii: vii configured from Nix. The module generates a main.go
# from the enabled packages (settings are applied over each package's
# defaults with app.Configure), builds it, and puts the tools it needs on
# its PATH. For anything Nix can't express, add Go files (extraGo) or
# replace the generated main.go (configFile).
self:
{
  config,
  lib,
  pkgs,
  ...
}:
let
  cfg = config.programs.vii;
  vii = self.lib.${pkgs.stdenv.hostPlatform.system};
  mod = "github.com/jim-ww/vii";

  # A package spec: its import path (relative to the module), whether it
  # has a configuration (Defaults(); else only Bundle()), the tools it runs
  # and a description. The Go package name is the path's last element.
  spec = path: configurable: tools: description: rec {
    inherit path tools description;
    name = baseNameOf path;
    base = if configurable then "${name}.Defaults()" else null;
  };

  languages = with pkgs; {
    go = spec "lang/golang" true [
      go
      gopls
      golangci-lint
    ] "Go: gopls (gofumpt, organize imports, staticcheck, hints) and golangci-lint";
    templ = spec "lang/templ" true [ templ ] "templ: language server, templ fmt, templ generate on save";
    typescript = spec "lang/typescript" false [
      typescript-language-server
      biome
    ] "TypeScript and JavaScript: typescript-language-server, biome";
    svelte = spec "lang/svelte" false [
      svelte-language-server
      biome
    ] "Svelte: svelteserver, biome";
    web = spec "lang/web" false [
      vscode-langservers-extracted
      biome
    ] "HTML, CSS and JSON: vscode language servers, biome";
    tailwind = spec "lang/tailwind" true [
      tailwindcss-language-server
      biome
    ] "Tailwind CSS: language server and class sorting (biome) in projects using Tailwind";
    nix = spec "lang/nix" true [
      nil
      nixfmt
    ] "Nix: nil, nixfmt";
    lua = spec "lang/lua" true [
      lua-language-server
      stylua
    ] "Lua: lua-language-server, stylua";
    python = spec "lang/python" true [
      basedpyright
      ruff
    ] "Python: basedpyright, ruff";
    sql = spec "lang/sql" true [ sqls ] "SQL: sqls";
    docker = spec "lang/docker" true [
      dockerfile-language-server
      docker-compose-language-service
    ] "Dockerfiles and compose files: their language servers";
  };

  # Languages formatted and linted by biome take a fallback biome config.
  biomeLanguages = [
    "typescript"
    "svelte"
    "web"
  ];

  features = with pkgs; {
    git = spec "git" true [ git ] "git change signs, hunks and blame";
    pick = spec "pick" true [ ripgrep ] "file, grep, buffer and line pickers";
    session = spec "session" true [ ] "remembered cursor positions and recent files";
    comment = spec "comment" true [ ] "gc comment operator";
    pairs = spec "pairs" false [ ] "auto-closing brackets and quotes";
    surround = spec "surround" false [ ] "ds, cs and visual S surround";
    autoreload = spec "autoreload" true [ ] "reloading files changed by other programs";
    undofile = spec "undofile" true [ ] "undo history kept across sessions";
    editorconfig = spec "editorconfig" false [ ] ".editorconfig indentation, tab and line widths, trailing whitespace and final newline";
    fold = spec "fold" true [ ] "folds (zf, zo, zc, zM, zR…) made by hand or found by indentation, language server or tree-sitter (settings.method, settings.level)";
    loclist = spec "loclist" false [ ] "a location list per window (]l, :lnext, :lopen…)";
    arglist = spec "arglist" false [ ] "the argument list (:args, :next, :argdo…)";
    vimgrep = spec "vimgrep" false [ ] ":vimgrep, and :lvimgrep with loclist";
    keywordprg = spec "keywordprg" true [ ] "K looks up the word under the cursor with man (settings.program)";
    inspect = spec "inspect" false [ ] "ga, :registers, :marks, :jumps, :undolist and :messages";
    vimex = spec "vimex" false [ ] ":mark, :delmarks, :put, :retab, :update, :saveas, :bufdo and :windo";
    lineundo = spec "lineundo" false [ ] "U restores the line changed last";
    reindent = spec "reindent" false [ ] "the = operator, reindenting by bracket nesting";
    changelist = spec "changelist" false [ ] "g; and g, through the places changed, and :changes";
    gotofile = spec "gotofile" false [ ] "gf and <C-w>f open the file under the cursor, gx opens it or a URL with xdg-open";
    increment = spec "increment" false [ ] "<C-a> and <C-x> add to and subtract from numbers";
    textformat = spec "textformat" true [ ] "gq and gw, and breaking lines typed past textwidth (settings.width)";
  };

  extras = {
    yankflash = spec "x/yankflash" true [ ] "flash yanked text";
    cursorline = spec "x/cursorline" true [ ] "highlight the cursor line";
    trailing = spec "x/trailing" true [ ] "mark trailing whitespace";
    ruler = spec "x/ruler" true [ ] "highlight text past a column";
    lspstatus = spec "x/lspstatus" false [ ] "language servers in the status line";
    statusline = spec "x/statusline" true [ ] "a status line with servers, diagnostic counts and position";
    readline = spec "x/readline" false [ ] "readline word keys in insert mode";
    run = spec "x/run" true [ ] "keys running interactive programs (shell, file manager)";
    delve = spec "x/delve" true [
      pkgs.delve
      pkgs.go
    ] "Go breakpoints, delve and go test keys";
    markdown = spec "x/markdown" true [ ] "markdown rendered in place";
    filter = spec "x/filter" true [ ] "shell commands: !motion, :range!cmd, :!cmd, :|cmd, :r !cmd, :w !cmd, :make";
    tabs = spec "x/tabs" true [ ] "tab pages (:tabnew, gt, gT)";
    wordcomplete = spec "x/wordcomplete" true [ ] "words from the open buffers in the completion menu while typing";
    pathcomplete = spec "x/pathcomplete" true [ ] "file paths in the completion menu while typing (after a /)";
  };

  settingsType = lib.types.attrsOf lib.types.anything;

  settingsOption =
    what:
    lib.mkOption {
      type = settingsType;
      default = { };
      description = ''
        Settings applied over the ${what}'s defaults: attribute names are
        Go field names (any case), nested attribute sets merge, null turns
        a part off. Invalid settings fail the build.
      '';
    };

  packageOptions =
    default: s:
    {
      enable = lib.mkOption {
        type = lib.types.bool;
        inherit default;
        description = "Whether to enable ${s.description}.";
      };
      tools = lib.mkOption {
        type = lib.types.listOf lib.types.package;
        default = s.tools;
        defaultText = lib.literalExpression "default tools";
        description = "Programs put on vii's PATH for this package.";
      };
    }
    // lib.optionalAttrs (s.base != null || builtins.elem s.name biomeLanguages) {
      settings = settingsOption "package";
    };

  biomeOption =
    what:
    lib.mkOption {
      type = lib.types.nullOr settingsType;
      default = null;
      example = {
        html.formatter.enabled = true;
      };
      description = ''
        biome configuration (biome.json contents) for ${what} in projects
        without their own.
      '';
    };

  languageOptions =
    name: s:
    lib.mkOption {
      type = lib.types.submodule {
        options =
          packageOptions false s
          // lib.optionalAttrs (builtins.elem name biomeLanguages) {
            biome = biomeOption "this language";
          }
          // lib.optionalAttrs (name == "web") {
            htmlBiome = biomeOption "HTML";
          };
      };
      default = { };
      description = s.description;
    };

  groupOptions =
    default: specs:
    lib.mapAttrs (
      _: s:
      lib.mkOption {
        type = lib.types.submodule { options = packageOptions default s; };
        default = { };
        description = s.description;
      }
    ) specs;

  # Go code generation.

  goString = builtins.toJSON;

  biomeExpr =
    conf:
    if conf == null then
      "biome.Defaults()"
    else
      "biome.Options{Command: \"biome\", ConfigDir: ${goString "${pkgs.writeTextDir "biome.jsonc" (builtins.toJSON conf)}"}}";

  baseExpr =
    name: s: c:
    if name == "web" then
      "web.With(${biomeExpr c.biome}, ${biomeExpr c.htmlBiome})"
    else if builtins.elem name biomeLanguages then
      "${s.name}.With(${biomeExpr c.biome})"
    else
      s.base;

  bundleExpr =
    base: settings: name:
    if base == null then
      "${name}.Bundle()"
    else if settings == { } then
      "${base}.Bundle()"
    else
      "app.Configure(${base}, ${goString (builtins.toJSON settings)}).Bundle()";

  enabledLanguages = lib.filterAttrs (n: _: cfg.languages.${n}.enable) languages;

  # The enabled packages of a group, with their key and options.
  enabledIn =
    specs: conf:
    lib.mapAttrsToList (
      key: s:
      s
      // {
        inherit key;
        conf = conf.${key};
      }
    ) (lib.filterAttrs (n: _: conf.${n}.enable) specs);
  enabled =
    enabledIn languages cfg.languages ++ enabledIn features cfg ++ enabledIn extras cfg.extras;

  # Entries: import paths and package expressions, in installation order.
  entries = [
    {
      # Every language definition (detection, comments, indentation),
      # also for languages without a package.
      imports = [ "lang" ];
      expr = "lang.Bundle()";
    }
  ]
  ++ lib.optional (cfg.lsp.settings != { }) {
      imports = [ "lsp" ];
      expr = bundleExpr "lsp.Defaults()" cfg.lsp.settings "lsp";
    }
    ++ lib.optional (cfg.format.settings != { }) {
      imports = [ "format" ];
      expr = bundleExpr "format.Defaults()" cfg.format.settings "format";
    }
    ++ lib.optional cfg.options.enable {
      imports = [ "options" ];
      expr = bundleExpr "options.Defaults()" cfg.options.settings "options";
    }
    ++ lib.optional (cfg.theme.base16 != null) {
      imports = [ "x/base16" ];
      expr = bundleExpr "base16.Config{}" (
        lib.filterAttrs (n: _: builtins.match "base0[0-9A-F]" n != null) cfg.theme.base16
        // {
          background = cfg.theme.background;
        }
      ) "base16";
    }
    ++ lib.optional cfg.highlight.enable {
      imports = [
        "highlight"
        "highlight/treesitter"
        "highlight/chroma"
      ];
      expr = bundleExpr "highlight.Defaults(highlight.Chain(treesitter.New(), chroma.Engine{}))" cfg.highlight.settings "highlight";
    }
    # The "treesitter" fold source, for fold.settings.method = "treesitter".
    ++ lib.optional (cfg.highlight.enable && cfg.fold.enable) {
      imports = [ "highlight/treesitter" ];
      expr = "treesitter.Folds()";
    }
    ++ map (s: {
      imports = [ s.path ] ++ lib.optional (builtins.elem s.key biomeLanguages) "lang/biome";
      expr = bundleExpr (baseExpr s.key s s.conf) (s.conf.settings or { }) s.name;
    }) enabled
    ++ lib.optional (cfg.keys != { }) {
      imports = [ "keys" ];
      expr = bundleExpr "keys.Config{}" cfg.keys "keys";
    };

  imports = lib.unique (lib.concatMap (e: e.imports) entries);

  rawMain = pkgs.writeText "main.go" ''
    // Generated by the vii home-manager module.
    package main

    import (
    	"${mod}/app"
    	"${mod}/editor"
    ${lib.concatMapStrings (i: "\t\"${mod}/${i}\"\n") imports})

    // packages are installed in order. Go files added with extraGo can
    // append to it from an init function.
    var packages = []editor.Package{
    ${lib.concatMapStrings (e: "\t${e.expr},\n") entries}}

    func main() { app.Run(packages...) }
  '';

  mainGo = pkgs.runCommand "main.go" { } "${pkgs.go}/bin/gofmt ${rawMain} > $out";

  tools =
    lib.optional pkgs.stdenv.hostPlatform.isLinux pkgs.wl-clipboard
    ++ lib.concatMap (s: s.conf.tools) enabled
    ++ cfg.extraPackages;

  editor = vii.build {
    mainGo = if cfg.configFile != null then cfg.configFile else mainGo;
    inherit (cfg) extraGo;
  };

  stylixColors = lib.attrByPath [
    "lib"
    "stylix"
    "colors"
    "withHashtag"
  ] null config;
in
{
  options.programs.vii = {
    enable = lib.mkEnableOption "vii, a modal terminal editor";

    finalPackage = lib.mkOption {
      type = lib.types.package;
      readOnly = true;
      description = "The configured vii, wrapped with its tools.";
    };

    generatedMain = lib.mkOption {
      type = lib.types.path;
      readOnly = true;
      description = "The generated main.go, for reference or as a start for configFile.";
    };

    options = {
      enable = lib.mkOption {
        type = lib.types.bool;
        default = true;
        description = "Whether to set the basic options (numbers, signs, search, brackets, wrapping, scrolloff, indentation, diagnostics).";
      };
      settings = settingsOption "options package (options.Config)";
    };

    theme = {
      base16 = lib.mkOption {
        type = lib.types.nullOr (lib.types.attrsOf lib.types.str);
        default = stylixColors;
        defaultText = lib.literalExpression "stylix's colors if stylix is enabled, else null";
        description = ''
          A base16 palette (base00 … base0F as "#rrggbb") to theme vii
          with; null keeps the terminal's colors.
        '';
      };
      background = lib.mkOption {
        type = lib.types.bool;
        default = false;
        description = "Whether to paint the background with base00 (off when the terminal already does).";
      };
    };

    highlight = {
      enable = lib.mkOption {
        type = lib.types.bool;
        default = enabledLanguages != { };
        defaultText = lib.literalExpression "true if any language is enabled";
        description = "Whether to enable syntax highlighting (tree-sitter, with chroma as fallback).";
      };
      settings = settingsOption "highlight package";
    };

    lsp.settings = settingsOption "language server client (lsp.Config: keys, completion)";
    format.settings = settingsOption "formatting (format.Config: on save, trimming)";

    languages = lib.mapAttrs languageOptions languages;

    keys = lib.mkOption {
      type = lib.types.submodule {
        options = lib.genAttrs [ "normal" "visual" "insert" ] (
          mode:
          lib.mkOption {
            type = lib.types.attrsOf lib.types.str;
            default = { };
            description = "Key bindings in ${mode} mode.";
          }
        );
      };
      default = { };
      apply = k: lib.filterAttrs (_: v: v != { }) k;
      example = {
        normal."<Space>q" = "line-diagnostics";
        normal."<Space>?" = ":keys";
      };
      description = ''
        Keys (vim notation) bound to what is already there by name: an
        action as `:keys` lists it, or a command line starting with ":".
        An empty string unbinds. Installed last, so it overrides package
        bindings.
      '';
    };
    extras = groupOptions false extras;

    extraGo = lib.mkOption {
      type = lib.types.listOf lib.types.path;
      default = [ ];
      description = ''
        Go files compiled into the configuration (package main). They can
        add packages with
        `func init() { packages = append(packages, mything.Bundle()) }`.
      '';
    };

    configFile = lib.mkOption {
      type = lib.types.nullOr lib.types.path;
      default = null;
      description = "A main.go used instead of the generated one; the module then only builds it and provides tools.";
    };

    extraPackages = lib.mkOption {
      type = lib.types.listOf lib.types.package;
      default = [ ];
      description = "More programs on vii's PATH.";
    };
  }
  // groupOptions false features;

  config = lib.mkIf cfg.enable {
    programs.vii.finalPackage = vii.wrap {
      inherit editor tools;
    };
    programs.vii.generatedMain = mainGo;
    home.packages = [ cfg.finalPackage ];
  };
}
