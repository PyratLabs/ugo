# uGo

The ubiquitous `./go` script — as a Go binary.

## Overview

uGo is a CLI tool that executes project-specific commands defined in YAML configuration.
It follows the ThoughtWorks `./go` script pattern: provide a common vocabulary for each
project, with verbs that are context-aware based on the current working directory.

The binary name is flexible — rename it and the help text and config file name follow
automatically, allowing multiple instances for different projects.

## Quick Start

### Install

```bash
go install github.com/PyratLabs/ugo@latest
```

Or build from source:

```bash
go build -o ugo .
```

### Create a config

Create `<binary-name>.yaml` in your project root:

```yaml
tools:
  ansible-playbook:
    min_version: "2.10.0"
    version_cmd: "ansible-playbook --version"
    download_url: "https://docs.ansible.com/ansible/latest/installation_guide/intro_installation.html"
  go:
    min_version: "1.25.0"
    version_cmd: "go version"
  kubectl:
    download_url: "https://kubernetes.io/docs/tasks/tools/"

commands:
  plan:
    cmd: ansible-playbook --check environments/${environment}/inventory.yaml playbooks/${playbook}.yaml
    description: "Run an ansible playbook in check mode."
    arguments:
      - name: environment
        match: "environments/*/inventory.yaml"
      - name: playbook
        match: "playbooks/*.yaml"
  lint:
    cmd: go test ./...
    description: "Run test suite"
  deploy:
    cmd: kubectl apply -f ./deployments/${service} --context ${region}
    description: "Deploy a service"
    arguments:
      - name: service
        match: "[a-z][a-z0-9-]+"
      - name: region
        values: [us-east-1, eu-west-1, ap-southeast-1]
```

### Run commands

```bash
ugo plan dev ensure-ssh   # runs: ansible-playbook --check environments/dev/inventory.yaml playbooks/ensure-ssh.yaml
ugo lint                  # runs: go test ./...
ugo check                 # verify tool dependencies
ugo version               # print the version
ugo plan --help           # shows argument validation rules
ugo --no-color            # disable colored output
```

## Configuration

uGo loads configuration from two locations and merges them (local overrides global):

| Scope    | Path                                       |
|----------|--------------------------------------------|
| Global   | `~/.config/<binary>/config.yaml`           |
| Local    | `<project-root>/<binary>.yaml`             |

Unknown keys are an error, so a typo such as `command:` for `cmd:` fails loudly instead of loading a verb that does nothing.

### Shell options

Set `shell_options` to prepend shell flags to all commands that run via `sh -c` (every `cmd` — single-line and multiline — and all `cmds` items):

```yaml
shell_options: "set -euo pipefail"
```

This enables strict mode: exit on error (`-e`), unset variable error (`-u`), and pipe failure detection (`-o pipefail`).

A local config's `shell_options` overrides the global one, but an *empty* local value means "inherit" — a local config cannot currently clear globally-set shell options.

### Config format

#### Tools

```yaml
tools:
  <binary>:
    min_version: "<semver>"        # optional minimum version
    max_version: "<semver>"        # optional maximum version
    version_cmd: "<cmd>"           # how to get the version string; runs via sh -c (defaults to "<binary> --version")
    download_url: "<url>"          # shown if tool is missing (optional)
```

If no `min_version` or `max_version` is specified, uGo only checks that the tool exists in `$PATH`:

```yaml
tools:
  terraform:                       # just check it exists
    download_url: "https://terraform.io/downloads"
```

#### Commands

```yaml
commands:
  <verb>:
    cmd: "<single command with ${arg} templates>"      # string: runs via "sh -c", so quoting, pipes, and && work
    cmds:                                              # list: each item runs via sh -c (supports shell features)
      - "echo ${arg}"
      - |
        echo "multi-line"
        echo "script"
    env:                                               # optional: environment variables (supports ${arg} / ${prompt} expansion)
      MY_VAR: "value"
      TOKEN: "${api_token}"
    description: "<short help text>"
    group: <group-name>            # optional: help output section (see Groups)
    arguments:                     # positional argument definitions (optional)
      - name: <arg1>
        values: [val1, val2]       # optional: restrict to enum values
        match: "<glob or regex>"   # optional: validate with file glob or regex
    prompts:                       # interactive prompts (optional)
      - name: api_token
        description: "Enter your API token"
        sensitive: true            # optional: masks input and display
    platforms:                     # OS/arch-specific variants (optional, see Platforms)
      - os: darwin
        arch: arm64
        cmd: "<command for this platform>"
```

#### Platforms

A command can provide OS- and architecture-specific variants. `os` and `arch` match Go's [`runtime.GOOS` and `runtime.GOARCH`](https://go.dev/doc/install/source#environment) values (`darwin`, `linux`, `windows` / `amd64`, `arm64`, ...) case-insensitively; an omitted field matches anything, and a value that isn't a known GOOS/GOARCH prints a warning so a typo can't silently hide a verb. The first matching entry wins, in YAML order. Only `cmd`/`cmds` vary per platform — a matching variant replaces both; `env`, `arguments`, and `prompts` stay shared:

```yaml
commands:
  build:
    description: "Build the project"
    cmd: make build                # fallback when no platform entry matches
    platforms:
      - os: darwin
        arch: arm64
        cmd: make build-darwin-arm64
      - os: windows                # any arch
        cmds:
          - ./build.bat
```

If no entry matches and there is no top-level `cmd`/`cmds` fallback, the verb is unavailable on that platform: it is hidden from help and cannot run.

#### Groups

Groups organise verbs into named sections in the help output. Assign a verb to a group with `group:`; optionally declare groups at the top level to control section titles and display order:

```yaml
groups:
  - name: infra
    description: "Infrastructure Commands"   # section title in help output
  - name: dev
    description: "Development Commands"

commands:
  plan:
    group: infra
    cmd: ansible-playbook --check ...
  lint:
    group: dev
    cmd: go test ./...
  whoami:                          # ungrouped verbs still work
    cmd: whoami
```

```bash
$ ugo --help
...
Infrastructure Commands:
  plan        Run an ansible playbook in check mode.

Development Commands:
  lint        Run test suite

Other Commands:
  whoami      Show current user and host

Built-in Commands:
  check       Check required tool dependencies
  help        Help about any command
  version     Print the version number
```

The `groups:` block is optional — referencing an undeclared group auto-creates one titled with its name, appended alphabetically after the declared groups. Declared groups appear in YAML order; groups no verb references are hidden. Once any verb is grouped, ungrouped verbs are listed under "Other Commands" and `check`/`help`/`version` under "Built-in Commands". Configs without groups keep the flat "Available Commands" list.

When global and local configs both declare groups, they merge by name: global groups keep their order, local-only groups are appended, and a local group overrides the description of a same-named global one.

#### Prompts

Prompts collect user input interactively at runtime. Values are referenced in `cmd`/`cmds`/`env` via `${name}` templates, just like arguments.

```yaml
commands:
  deploy:
    cmd: kubectl apply -f ${manifest} --token ${api_token}
    description: "Deploy with an API token"
    arguments:
      - name: manifest
        match: "*.yaml"
    prompts:
      - name: api_token
        description: "Enter API token"
        sensitive: true
```

| Field | Description |
|-------|-------------|
| `name` | Template variable name (used as `${name}` in commands) |
| `description` | Question shown to the user at the prompt |
| `sensitive` | If `true`, input is hidden during entry and displayed as `********` in command output. The value is passed to the command through its **environment** instead of being expanded into the command text — the shell expands `${name}` at run time, so the secret never appears in the process argv. The name must be a valid shell variable name (letters, digits, underscores, not starting with a digit); a verb with an invalid one is skipped with a warning |
| `from_env_var` | If set, the prompt is skipped when this environment variable is already set; its value is used directly. Falls through to interactive prompt when unset or empty |

Running the above command will prompt for the token, mask it on screen, expand `${manifest}` as text, and hand `${api_token}` to the shell to expand from the environment:

```bash
$ ugo deploy deployment.yaml
Enter API token:         # input is hidden
🚀 deploy: kubectl apply -f deployment.yaml --token ********
```

With `from_env_var`, if the environment variable is set, no prompt appears:

```bash
$ API_TOKEN=sk-abc123 ugo deploy deployment.yaml
🚀 deploy: kubectl apply -f deployment.yaml --token ********
```

The help output shows the env var fallback:

```bash
Prompts:
  api_token           Enter API token (or $API_TOKEN) (sensitive)
```

#### Environment variable expansion

`env` values support `${name}` template expansion from both arguments and prompts:

```yaml
commands:
  deploy:
    cmds:
      - 'echo "$MY_TOKEN"'
    env:
      MY_TOKEN: "${api_token}"
    prompts:
      - name: api_token
        description: "Enter API token"
        sensitive: true
```

#### Argument validation

Arguments support three validation modes:

| Mode | Config | Behavior |
|------|--------|----------|
| **Enum** | `values: [dev, staging, prod]` | Value must be in the list |
| **Glob** | `match: "playbooks/*.yaml"` | Checks files on disk; accepts the matched path, or exactly the name help displays (directory name for directory globs, basename without extension otherwise) |
| **Regex** | `match: "[a-z]+"` | Full-string regex match (auto-anchored) |
| **Exclude** | `exclude: [default]` | Disallowed values (hidden from help output) |

Glob vs regex is auto-detected: if the pattern contains `*` or `?` it's treated as a file glob.

Because `${name}` values are expanded unquoted into `sh -c`, a `match`-constrained argument additionally requires its value to be **shell-safe**: letters, digits, and `_.@%+=:,/-` only — no spaces, quotes, operators, or substitutions, and not empty. This is what makes `match` a real safety boundary for untrusted input (filenames in a cloned repo can contain `;` or `$(...)`); glob matches that fail the check are hidden from help. `values` enums are exempt — you wrote them. If a value must be passed through as raw shell text, opt out per argument with `raw: true`:

```yaml
arguments:
  - name: opts
    match: ".+"
    raw: true   # value is expanded as shell text; no shell-safety check
```

### Command execution

Every `cmd` runs via `sh -c`, so shell features — quoting, embedded whitespace, pipes (`|`), and operators (`&&`, `||`, redirects) — behave as written:

```yaml
commands:
  plan:
    cmd: terraform workspace select "${workspace}" && terraform plan
    description: "Select a workspace and plan"
```

**`cmd` with multiline** — runs the entire block as a shell script via `sh -c`:

```yaml
commands:
  plan:
    cmd: |
      terraform workspace select -or-create=true "${workspace}"
      terraform plan
    description: "Run a terraform plan"
```

**`cmds` list** — each item runs via `sh -c`, so shell features (variables, subshells, pipes) work:

```yaml
commands:
  deploy:
    cmds:
      - 'echo "Deploying to $ENV"'
      - |
        echo "Running in subshell"
        (
          cd /tmp && pwd
        )
    env:
      ENV: "production"
    description: "Deploy with shell features"
```

### Exclude values

Combine `match` with `exclude` to hide certain values from glob matches:

```yaml
commands:
  plan:
    cmd: terraform workspace select "${workspace}" && terraform plan
    arguments:
      - name: workspace
        match: config/*.yaml
        exclude: [default]
```

Excluded values are rejected during validation and hidden from help output.

### Example

```bash
# config: cmd: ansible-playbook environments/${environment}/inventory.yaml
# args:   environment with match "environments/*/inventory.yaml"

ugo plan dev    →   ansible-playbook environments/dev/inventory.yaml
ugo plan test   →   ❌ argument 'environment': no file matching pattern "environments/*/inventory.yaml" found for value "test"
```

### Enum values

```bash
# config: cmd: kubectl apply -f ./deployments/${service} --context ${region}
# args:   region with values [us-east-1, eu-west-1, ap-southeast-1]

ugo deploy api us-east-1   →   kubectl apply -f ./deployments/api --context us-east-1
ugo deploy api us-west-2   →   ❌ argument 'region': value "us-west-2" not in allowed values: [us-east-1, eu-west-1, ap-southeast-1]
```

Running a verb without required arguments shows the error followed by argument and prompt validation rules:

```bash
$ ugo plan

❌ expected 2 argument(s) for 'plan': environment, playbook

Arguments:
  environment         dev, staging, prod
  playbook            ensure-ssh, setup-db

Usage:
  ugo plan <environment> <playbook> [flags]
```

When prompts are defined, they appear in the help output:

```bash
$ ugo deploy --help

Arguments:
  manifest            *.yaml

Prompts:
  api_token           Enter API token (sensitive)

Usage:
  ugo deploy <manifest> [flags]
```

## Tool Dependency Checks

Before executing any verb, uGo verifies each configured tool exists in `$PATH`. Version constraints are **not** enforced pre-flight — they execute the configured `version_cmd`s, which would slow every invocation.

`ugo check` runs the full validation:

- Verifies each binary exists in `$PATH`
- Extracts version from `version_cmd` output
- Compares against `min_version` and `max_version` using semver

```bash
$ ugo check
  ✅ ansible-playbook (v2.20.5)
  ✅ docker (v28.5.1)
  ✅ All tool dependencies satisfied

$ ugo check
  ❌ nonexistent-tool is not installed, download at: https://example.com
  ✅ docker (v28.5.1)

  ❌ Tool checks failed
```

## Security

uGo's job is to run commands you have configured, so **the configuration and the argument values you pass are trusted inputs**. A few properties are worth understanding:

### Configuration is loaded from the working directory

uGo reads `./<binary>.yaml` from the current directory and merges it over your global config. Running a verb — or `ugo check` — executes the `version_cmd` of each configured tool found on your `$PATH`, and runs the verb's `cmd`/`cmds` via `sh -c`. Changing into a directory and running a verb therefore runs *that directory's* configuration, the same way `make`, `npm run`, or a `./go` script would.

To guard against running an unfamiliar repository's config, uGo gates the **local** config behind a trust prompt (see [Trusting a directory](#trusting-a-directory)). The global config (`~/.config/<binary>/config.yaml`) is user-owned and always trusted. `ugo --help` and `ugo version` never execute anything from the config, so they are safe to run anywhere.

### Trusting a directory

The first time you run a verb (or `ugo check`) in a directory with a local config, uGo asks before executing anything:

```bash
$ ugo build

    ⚠️  /home/me/project/ugo.yaml is not trusted.
    Running a verb here will execute the commands defined in this file.

    Commands this file defines:
      build: go build -o ugo .
        env: CGO_ENABLED=0

    Trust it? [y/N]:
```

The prompt lists everything in the file that executes so you can see what you are approving, not just a path and a hash: `shell_options`, each verb's first line (with a count of the lines that follow) and its `env`, and the version command `check` runs for each tool (`version_cmd`, or `<tool> --version` when unset).

Answering `y` records the config as trusted and runs it; anything else aborts without executing. Trust is **content-addressed**: uGo stores the path together with a SHA-256 of the file's contents in `~/.config/<binary>/trust.json`. If the config is later edited (e.g. a `git pull` changes it), trust is automatically revoked and you are prompted again.

For non-interactive use (CI/CD), pass `--trust` to skip the prompt and record the config as trusted:

```bash
ugo --trust build
```

When no terminal is attached and `--trust` is not given, uGo refuses to run rather than executing an untrusted config silently. To revoke trust, delete the relevant entry (or the whole file) from `~/.config/<binary>/trust.json`.

### Argument and prompt values are expanded as shell text

`${name}` placeholders are substituted into the command string *before* it is handed to `sh -c`, and the values are **not** shell-quoted. A value like `foo; rm -rf ~` placed in an unconstrained argument runs as written. (Sensitive prompt values are the exception — they travel via the environment instead; see [Secrets](#secrets).)

If a verb can receive values from an untrusted or external source (CI variables, webhooks, etc.), constrain those arguments:

- `values: [...]` — accept only an explicit set (exact match), or
- `match: "<regex-or-glob>"` — validate against a fully-anchored regex, or an on-disk glob.

`match`-constrained values are then also checked to be **shell-safe** (letters, digits, and `_.@%+=:,/-` — see [Argument validation](#argument-validation)), so a filename containing `;` or `$(...)`, or a value accepted by a permissive pattern, cannot break out of the command. Set `raw: true` on an argument to opt out of that check when the value is intentionally shell text.

Arguments with neither `values` nor `match` are accepted verbatim and trusted as shell text. Unresolved `${name}` placeholders (a typo, or a deliberate `$HOME`) are passed through unchanged and expanded by the shell, so `$1` in an `awk` program or `$v` in a `jq` filter works as written.

### Secrets

`sensitive: true` values are never expanded into the command text. The script handed to `sh -c` is visible in the process list (`ps`, `/proc/<pid>/cmdline`) to other local users while it runs, so uGo instead injects the value into the command's environment (readable only by the same user) and leaves `${name}` in the script for the shell to expand.

Two caveats remain:

- shell tracing through `shell_options` (e.g. `set -x`) echoes commands *after* the shell expands them — including the secret — to stderr; avoid it for verbs with sensitive prompts.
- because the shell performs the expansion, a `${name}` inside single quotes (where the shell does not expand) stays literal. Non-sensitive prompts and arguments are still expanded as text by uGo, as before.

An explicit `env:` key with the same name as a sensitive prompt takes precedence over the injected value.

## Colored Output

uGo uses UTF-8 icons and colors for status output. Use `--no-color` to disable:

```bash
ugo --no-color plan dev ensure-ssh
```

Setting the [`NO_COLOR`](https://no-color.org) environment variable (to any non-empty value) has the same effect; `--no-color=false` overrides it.

## Further Reading

- [In Praise of the `./go` Script — Part I](https://www.thoughtworks.com/insights/blog/praise-go-script-part-i)
- [In Praise of the `./go` Script — Part II](https://www.thoughtworks.com/insights/blog/praise-go-script-part-ii)

## Author

Xan Manning, 2020
