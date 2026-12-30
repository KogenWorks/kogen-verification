# Keep prepared builds between runs

Slug: keep-prepared-builds-between-runs
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Keep prepared builds between runs

Slug: keep-prepared-builds-between-runs

### Problem

Kogen's verification checks work in fresh copies of a project. The dependencies compiled in such a copy are kept only until the run ends, so the next run on the same project compiles them all again. studio queue run and our Factory runner have no such reuse of their own.

Measured on 30 Dec 2026 on an Elixir project of ours (Studio), Linux, file system without copy-on-write, two cores, three runs each on a shared machine: a fresh clone needed 124 seconds (median) to fetch dependencies, compile and run a small set of tests. A new copy that was given its own copy of already compiled dependencies needed 52 to 54 seconds. Copying 87 MB of dependencies took about 1 second. Copying the whole build folder as well saved nothing: the project's own code was compiled again anyway.

A single kept folder was faster still (23 seconds) but is not clean: after one run had changed a dependency, a later change that needed that edit passed its test there and failed in a clean copy.

Kogen's checks also fill each fresh copy with every ignored file of the person's checkout, so dependencies changed by hand or by an earlier check travel into the next copy.

### Need

One way of preparing a fresh copy, owned by kogen-verification, that keeps prepared dependencies on the machine between runs. Kogen's own checks use it, and so can any other program without a Kogen Intent: a Go function, and a command in this repository, `go run ./cmd/prepare-copy --repo <repository> --commit <commit> --into <new folder> --setup <command>` (`--setup` may repeat). It leaves a copy of that commit with its dependencies prepared and prints one line: `reused` or `prepared`, with the seconds. studio queue run and the Factory will use it later; that is not part of this change.

- A second run on an unchanged project does not compile or install its dependencies again, in Elixir and in JavaScript projects.
- Kept dependencies are used only when nothing that shapes them has changed: lock files, manifests, build configuration, setup commands, tool versions and the kind of machine.
- They are saved only from a setup of committed code (the commit the work starts from) run in its own copy, before any check of a proposed change. When a proposed change alters one of those inputs, its copy is prepared from its own files and nothing from it is kept. Nothing a check writes is ever carried into a later copy.
- In a project with a lock file, kept dependencies replace the copying of dependency and build folders from the person's checkout. Other ignored files are still copied as today.
- Each copy gets its own files: copy-on-write where the file system supports it, a plain copy where it does not.
- The project's own code is always compiled from the copy, never taken from a kept folder. The proposed change itself, committed or not, is checked as today.
- Two runs at once are safe. A run killed at any moment leaves nothing that a later run would use or trip over.
- Kept dependencies have a size limit, the oldest are removed first, and a setting turns keeping off.
- Kogen's checks and the command say whether they reused kept dependencies or prepared them, and how long that took.

What stays: the same checks and verdicts, and a project with no lock file behaves as today.

### Acceptance

1. In an Elixir and a JavaScript project, the command run a second time on the same commit prints `reused` and compiles or installs no dependency; a second Kogen check run on the unchanged project reports reuse too.
2. After a lock file, a setup command or a tool version changes, the next run prints `prepared`.
3. With dependencies already kept, a commit that omits a source file its tests need still fails its tests in the prepared copy.
4. A file written into a dependency in one prepared copy, or in the person's checkout, is not in the next copy.
5. On a file system without copy-on-write, 1 to 4 hold.
6. Two runs started together on the same project both end with a complete copy.
7. A run killed while saving or copying is followed by a run that succeeds and uses nothing half saved.
8. A project with no lock file is checked as today.
