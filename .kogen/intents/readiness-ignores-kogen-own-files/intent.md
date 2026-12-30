# Stop readiness counting Kogen's own files

Slug: readiness-ignores-kogen-own-files
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Stop readiness counting Kogen's own files

Slug: readiness-ignores-kogen-own-files

### Problem
In a repository whose .gitignore has no .kogen/local/ line, Shape's readiness check runs setup in a clean copy, Kogen writes its own setup record there, and the check counts it as a changed file. Every otherwise ready Intent is refused with only ".kogen/local/setup.json". Shape cannot repair that, uses all its rounds and the work is held.

### Need
Kogen's own local files never count as changes, whatever the repository ignores. Real changes made by setup are still refused, and the refusal says what happened.

### Acceptance
1. With no .kogen/local/ line in .gitignore, an otherwise ready Intent passes readiness.
2. When setup edits a tracked file, the refusal's detail lines include "readiness changed candidate files" as well as that file's name, so a caller showing only the lines still says what happened.
