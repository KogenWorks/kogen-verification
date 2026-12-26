#!/bin/sh
set -eu
GOFLAGS=-trimpath go test ./spec
printf 'spec checks: all ok\n'
