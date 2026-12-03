# Maia Local

Play standard chess against Maia in your browser. The local app contains the Chessground interface and serves it on loopback. Lc0 and all nine Maia models run on your computer.

## Run an offline build

Download the artifact for your OS and CPU from a successful [GitHub Actions build](https://github.com/xangelkai/chess/actions/workflows/ci.yml). Extract the artifact ZIP, then extract the enclosed `.tar.gz`. Keep the executable, `engine/`, and `models/` together.

| Platform | Targets | Command from the extracted directory |
| --- | --- | --- |
| macOS | Intel x64 and Apple Silicon | `./maia-local` |
| Linux | x64 and ARM64 | `./maia-local` |
| Windows | x64 and ARM64 | `.\maia-local.exe` |

Open the URL printed in the terminal, normally `http://127.0.0.1:8765` or `http://localhost:8765`. Pass `-port 0` to use an automatically selected port. Stop the app with Ctrl+C. CI artifacts are unsigned.

The app starts with White against Maia 1500. **New game** lets you pick White or Black and a Maia model from 1100 through 1900. The level names identify the ratings used to train the models.

## Model updates

The bundled models work offline from first launch. In **Settings**, you can check for an update manually or opt in to checking automatically at startup. A check contacts the official CSSLab GitHub releases API. When a newer compatible Maia v1 model set is available, the app downloads all nine weights and installs them together after validating the files and checking that each model can play a legal move. New games use the update. The current game keeps its model. Failed checks leave the installed set available.

Settings and downloaded weights live in the OS user configuration directory under `maia-local`. Use `-data` to specify a different directory.

## Develop

Use Go 1.24 or later, Node.js 24 or later, and Lc0 v0.32.1 with the Eigen CPU backend. To build Lc0 locally, use the CI recipe in `scripts/build-engine.sh` with Meson, Ninja, and a C++20 compiler.

```sh
npm ci
npm run check
npm run build
go build -o maia-local .
./maia-local -fetch-models ./models
./maia-local -engine /absolute/path/to/lc0
```

On Windows, build with `go build -o maia-local.exe .` and pass the path to `lc0.exe`. The model-fetch command is a build-time convenience and needs internet access. Use `-models` to point at a different directory containing `v1.0/` and its nine weight files.

CI builds and exercises each desktop bundle against every real Maia level with external HTTP blocked through an unreachable proxy. It also checks move legality and update failure recovery. See [third-party notices](THIRD_PARTY.md).
