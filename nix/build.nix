# Building vii and configurations of it.
#
# A configuration is a Go main package importing vii. Nix builds from
# scratch every time, and compiling vii (tree-sitter grammars are C) takes
# most of a minute, so the Go build cache of all of vii is built once per
# vii version (`cache`) and configuration builds start from it: changing
# a configuration costs a few seconds.
{
  pkgs,
  lib ? pkgs.lib,
  vendorHash,
}:
let
  version = "0-unstable";

  # Only what the Go build reads, so docs and Nix files don't invalidate
  # the cache.
  src = lib.fileset.toSource {
    root = ./..;
    fileset = lib.fileset.unions [
      ../go.mod
      ../go.sum
      (lib.fileset.fileFilter (
        f:
        lib.any f.hasExt [
          "go"
          "c"
          "h"
          "scm"
        ]
        || f.name == "LICENSE"
      ) ./..)
    ];
  };

  # The minimal editor (the repository's main.go); its module download
  # serves every configuration, which need the same modules.
  minimal = pkgs.buildGoModule {
    pname = "vii";
    inherit version src vendorHash;
    proxyVendor = true;
    subPackages = [ "." ];
    ldflags = [
      "-s"
      "-w"
    ];
    meta = {
      description = "Modal terminal editor configured in Go";
      license = lib.licenses.gpl3Only;
      mainProgram = "vii";
    };
  };

  goEnv = ''
    export HOME=$TMPDIR GOPATH=$TMPDIR/go GOTOOLCHAIN=local GOSUMDB=off
    export GOPROXY=file://${minimal.goModules} GOFLAGS=-mod=mod CGO_ENABLED=1
  '';

  cache = pkgs.stdenv.mkDerivation {
    pname = "vii-go-cache";
    inherit version src;
    nativeBuildInputs = [ pkgs.go ];
    buildPhase = ''
      ${goEnv}
      export GOCACHE=$out
      go build -trimpath ./...
    '';
    dontInstall = true;
    dontFixup = true;
  };

  # build compiles a configuration: mainGo (a main.go file, or null for
  # the minimal editor's) plus extraGo files in the same package.
  build =
    {
      mainGo ? null,
      extraGo ? [ ],
    }:
    pkgs.stdenv.mkDerivation {
      pname = "vii-config";
      inherit version;
      dontUnpack = true;
      nativeBuildInputs = [ pkgs.go ];
      buildPhase = ''
        ${goEnv}
        mkdir cfg && cd cfg
        cp -r ${src} vii && chmod -R u+w vii
        cp ${if mainGo == null then "${src}/main.go" else mainGo} main.go
        ${lib.concatImapStrings (i: f: ''
          cp ${f} extra${toString i}_${baseNameOf f}
        '') extraGo}
        cat > go.mod <<EOF
        module viiconfig

        $(grep '^go ' vii/go.mod)

        require github.com/jim-ww/vii v0.0.0-00010101000000-000000000000

        replace github.com/jim-ww/vii => ./vii
        EOF
        cp vii/go.sum go.sum
        export GOCACHE=$TMPDIR/gocache
        cp -r ${cache} $GOCACHE && chmod -R u+w $GOCACHE
        mkdir -p $out/bin
        go build -trimpath -ldflags='-s -w' -o $out/bin/vii .
        # Settings errors and key conflicts fail the build.
        $out/bin/vii --check-config
      '';
      dontInstall = true;
      meta.mainProgram = "vii";
    };

  # wrap puts tools on the editor's PATH and sets environment variables.
  wrap =
    {
      editor,
      tools ? [ ],
      env ? { },
    }:
    pkgs.runCommand "vii"
      {
        nativeBuildInputs = [ pkgs.makeBinaryWrapper ];
        meta.mainProgram = "vii";
      }
      ''
        makeBinaryWrapper ${editor}/bin/vii $out/bin/vii \
          --suffix PATH : ${lib.makeBinPath tools} \
          ${lib.concatStrings (lib.mapAttrsToList (k: v: "--set ${k} ${lib.escapeShellArg v} ") env)}
      '';
in
{
  inherit
    minimal
    cache
    build
    wrap
    src
    ;
}
