# Working on vii

## Layout

- `text`: the persistent piece tree, marks and undo tree. No editor concepts.
- `editor`: the core (buffers, windows, modes, grammar, commands, rendering, tasks). It must not touch the OS: `editor/arch_test.go` forbids `os`, `os/exec`, `net`, `syscall` and tcell. Files go through `editor.FS`, programs through `term.Program`, background work through `editor.Go`.
- Everything else is a package installed with `Bundle()` or `Defaults()…Bundle()`. Nothing is enabled unless a `main.go` adds it; a package must not change behaviour of the core when absent.
- `app`: process start-up (arguments, terminal, clipboard). `term`, `osfs`, `osclip`: OS adapters.
- `x/`: optional extras. `internal/`: benchmarks, fuzzing, helpers.
- `nix/`: the flake's build and home-manager module (`programs.vii`), which generates a `main.go` from settings.

## Rules

- Keystrokes stay well under a millisecond, whatever the file size. Work that can take longer runs in the background on a snapshot (`editor.Go`) and applies its result only if the buffer didn't change meanwhile.
- Behaviour follows vim where vii has the same command; deviations are deliberate and kept few.
- The core stays small: the editing model and what vis has. Vim-only habits (folds, location lists, the argument list, `:vimgrep`, `K`, `U`, `=`, `ga` and listing commands, `:put`, `:retab`, `:bufdo`, `g;`, `gf`, `gx`, `<C-a>`, `gq`…) are optional packages built on the core's generic hooks (`Window.Var`, `AddSetting`, `AsDefault`, `PlaceList`, `Buffer.SetHidden`, events). A feature that would need changes across display, motions and operators doesn't go in the core; if it is worth having, the core gets one narrow generic hook for it.
- Errors reach the user as messages; nothing panics on bad input.

## Checks

```sh
go vet ./...
go test ./...
VII_FUZZ=5000 go test -run Fuzz ./editor ./internal/fuzz  # random keys; VII_FUZZ_SEED picks new inputs
go test -race ./...
go test -run xxx -bench . ./editor ./text ./internal/bench  # compare before and after a change
```

Editor tests run keys headlessly: `newEditor(t, "te|xt")` puts the cursor at `|`, `typeKeys(t, e, "dw")` types vim notation, `render(e, w, h)` draws to a grid. New behaviour comes with a test; performance work comes with a benchmark.

## Commits

One change per commit, semantic and lowercase: `feat: …`, `fix: …`, `perf: …`, `refactor: …`, `test: …`, `docs: …`, `build: …`.
