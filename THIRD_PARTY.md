# Third-party components

- [Chessground](https://github.com/lichess-org/chessground), including its bundled board and Cburnett piece styles, is used for the board interface. See the package's GPL-3.0-or-later license and asset notices.
- [Leela Chess Zero v0.32.1](https://github.com/LeelaChessZero/lc0/tree/v0.32.1) is distributed as a separate GPL-3.0-or-later engine executable. The build recipe is in `scripts/build-engine.sh`, and CI bundles the engine source alongside the executable.
- [Maia v1.0](https://github.com/CSSLab/maia-chess/releases/tag/v1.0) provides the model weights. The upstream project's [licensing clarification](https://github.com/CSSLab/maia-chess/issues/76) covers the GPL-3.0 release. See the [upstream source and training instructions](https://github.com/CSSLab/maia-chess/tree/v1.0).
- [notnil/chess](https://github.com/notnil/chess/tree/v1.10.0) implements the chess rules and uses the MIT license.
