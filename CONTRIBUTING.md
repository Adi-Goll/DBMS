# Contributing

## Set up the Tools

This repo pins its dev tools in `.mise.toml`. Install
[mise](https://mise.jdx.dev/getting-started.html), then from the top of the repo:

```sh
mise trust     # allow this repository's .mise.toml
mise install   # Go and every tool the checks below use
vale sync      # download the Vale packages named in .vale.ini
```

Run `mise activate` in your shell (see the mise docs) to put these tools on your `PATH`, or
prefix commands with `mise exec --`. The tools track `latest`, but mise keeps a version you
have, so run `mise upgrade` to get new ones.

## Run the Checks

| Command                  | What it does                                                      |
| ------------------------ | ----------------------------------------------------------------- |
| `mise run test`          | Run the unit tests with `gotestsum`                               |
| `mise run coverage`      | Run the tests with `-race` and write `coverage.out`               |
| `mise run lint`          | Run golangci-lint                                                 |
| `mise run fmt`           | Format the code with golangci-lint's formatters                   |
| `mise run proptest`      | Run the property tests in `_proptest/`, 1000 checks each          |
| `mise run proptest:lint` | Lint the property tests                                           |
| `mise run lint:md`       | Lint Markdown with `rumdl`                                        |
| `mise run lint:sh`       | Lint the scripts in `bin/` with `shellcheck`                      |
| `mise run lint:actions`  | Lint the GitHub Actions workflows with `actionlint`               |
| `mise run tidy`          | Run `go mod tidy` in both modules                                 |
| `mise run mutate:diff`   | Mutation-test the lines your branch changed against `origin/main` |
| `mise run mutate`        | Mutation-test the whole package (about 30 minutes)                |
| `vale <file>.md`         | Lint the prose of a Markdown file                                 |
| `mise run check`         | Check the `goreleaser` configuration                              |

`_proptest/` has its own `go.mod`, and the `_` at the start of its name keeps the root
`./...` patterns out of it, so `test` and `lint` skip the tests there. Run `proptest` and
`proptest:lint` too.

Before you open a pull request, run `test`, `lint`, `proptest`, `proptest:lint`, and `tidy`,
and commit any changes `tidy` makes. CI runs the same checks, plus `mutago` on the lines a
pull request changes. CI does not run the `lint:` tasks or Vale, so run the matching
one yourself when you change Markdown, a script, or a workflow.

## Write Commit Messages

Start the subject with the part of the code it changes, then what it does, phrased as a
command:
`dbms: free replaced pages after a split`. Use the body to explain what changed and why.

## Release

To cut a release, run `bin/release.sh vX.Y.Z` from a clean, pushed `main`. The script
signs the tag with `git tag -s`, so set up a key for signing tags in Git first. The tag push
starts the release workflow, which posts a signed source tarball and its SBOM.
