# Starlog

Nx workspace for the Starlog Go CLI and shared API contracts. Install Node.js/npm and Go, then run `npm install` once.

## Make commands

```sh
make install   # install Nx dependencies
make projects  # list discovered Nx projects
make test      # test all projects
make lint      # lint/vet all projects
make build     # build all projects
make clean     # reset Nx cache and daemon state
```

## Client apps as submodules

Add client repositories under `clients/<name>` as Git submodules. Each client should include an Nx `project.json` (or supported package manifest) defining its targets. Nx discovers projects from the files present in the checkout; an uninitialized submodule has no project files and is naturally skipped. Initialize a selected app with:

```sh
git submodule update --init clients/<name>
```

Avoid hard-coding optional client paths in root targets. To initialize all submodules, use `git submodule update --init --recursive`.

The existing Go CLI is the `cli` Nx project. Protobuf contracts remain in `proto/`; generated bindings are intentionally not checked in (see `proto/README.md`).
