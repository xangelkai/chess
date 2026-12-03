import { Chessground } from '@lichess-org/chessground';
import type { Key, Color } from '@lichess-org/chessground/types';
import '@lichess-org/chessground/assets/chessground.base.css';
import '@lichess-org/chessground/assets/chessground.brown.css';
import '@lichess-org/chessground/assets/chessground.cburnett.css';
import './style.css';

interface Game {
  id: number;
  fen: string;
  color: Color;
  turn: Color;
  level: number;
  legal: string[];
  moves: string[];
  last: string;
  result: string;
  reason: string;
  check: boolean;
  claim: boolean;
  thinking: boolean;
  error: string;
}

interface Settings {
  available: string;
  active: string;
  auto: boolean;
  updating: boolean;
  message: string;
}

function element<T extends HTMLElement>(id: string): T {
  return document.getElementById(id) as T;
}

async function api<T>(path: string, body?: object): Promise<T> {
  const response = await fetch('/api/' + path, body === undefined ? undefined : {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  });
  if (!response.ok) throw new Error((await response.json()).error);
  return response.json();
}

let game: Game | undefined;
let busy = false;
let poll: number | undefined;
let settingsPoll: number | undefined;
let promotionPending = false;
const status = element('status');
const error = element('error');
const history = element('moves');
const retry = element<HTMLButtonElement>('retry');
const draw = element<HTMLButtonElement>('draw');
const newDialog = element<HTMLDialogElement>('new-dialog');
const promotion = element<HTMLDialogElement>('promotion-dialog');
const settingsDialog = element<HTMLDialogElement>('settings-dialog');
const level = element<HTMLSelectElement>('level');
const color = element<HTMLSelectElement>('color');
const auto = element<HTMLInputElement>('auto');
const update = element<HTMLButtonElement>('update');
const ground = Chessground(element('board'), {
  movable: { free: false, events: { after: onMove } },
  premovable: { enabled: false },
  drawable: { enabled: false },
});

for (let rating = 1100; rating <= 1900; rating += 100) {
  level.add(new Option(String(rating), String(rating)));
}

function showError(message: string): void {
  error.textContent = message;
  error.hidden = !message;
}

function render(state: Game): void {
  game = state;
  const destinations = new Map<Key, Key[]>();
  if (!busy && !promotionPending) {
    for (const move of state.legal) {
      const from = move.slice(0, 2) as Key;
      const to = move.slice(2, 4) as Key;
      const squares = destinations.get(from) ?? [];
      if (!squares.includes(to)) squares.push(to);
      destinations.set(from, squares);
    }
  }

  ground.set({
    fen: state.fen,
    orientation: state.color,
    turnColor: state.turn,
    check: state.check,
    lastMove: state.last ? [state.last.slice(0, 2), state.last.slice(2, 4)] as Key[] : [],
    movable: { color: destinations.size ? state.color : undefined, dests: destinations },
  });
  element('opponent').textContent = 'Maia ' + state.level;
  status.textContent = state.result ? state.reason + ' · ' + state.result
    : state.thinking ? 'Maia is thinking…'
    : state.turn === state.color ? 'Your turn' : 'Maia could not move';
  retry.hidden = state.thinking || !state.error;
  draw.hidden = !state.claim;
  showError(state.error);
  history.replaceChildren();
  for (let index = 0; index < state.moves.length; index += 2) {
    const row = document.createElement('li');
    for (const move of state.moves.slice(index, index + 2)) {
      const span = document.createElement('span');
      span.textContent = move;
      row.append(span);
    }
    history.append(row);
  }
  history.scrollTop = history.scrollHeight;

  window.clearTimeout(poll);
  if (state.thinking && !busy) poll = window.setTimeout(refresh, 250);
}

async function refresh(): Promise<void> {
  if (busy) return;
  try {
    const current = game;
    const state = await api<Game>('game');
    if (!busy && game === current) render(state);
  } catch (error) {
    showError(String(error));
    poll = window.setTimeout(refresh, 1500);
  }
}

async function act(path: string, body: object): Promise<void> {
  if (busy) return;
  busy = true;
  if (game) render(game);
  try {
    game = await api<Game>(path, body);
    if (path === 'new') newDialog.close();
    busy = false;
    render(game);
  } catch (error) {
    busy = false;
    if (game) render(game);
    showError(String(error));
    poll = window.setTimeout(refresh, 1500);
  }
}

function onMove(from: Key, to: Key): void {
  if (!game || busy || promotionPending) return;
  const { id } = game;
  const ply = game.moves.length;
  const uci = from + to;
  if (game.legal.some(move => move.startsWith(uci) && move.length === 5)) {
    promotionPending = true;
    render(game);
    promotion.returnValue = '';
    promotion.addEventListener('close', () => {
      promotionPending = false;
      if (!game || game.id !== id) return;
      const piece = promotion.returnValue;
      if (piece) void act('move', { id, ply, move: uci + piece });
      else render(game);
    }, { once: true });
    promotion.showModal();
  } else {
    void act('move', { id, ply, move: uci });
  }
}

async function loadSettings(path = 'settings', body?: object): Promise<void> {
  auto.disabled = update.disabled = true;
  window.clearTimeout(settingsPoll);
  try {
    const settings = await api<Settings>(path, body);
    element('version').textContent = 'Installed: ' + settings.available
      + (settings.active === settings.available ? '' : ' · Current game: ' + settings.active);
    element('update-status').textContent = settings.updating ? 'Checking for Maia updates…' : settings.message;
    auto.checked = settings.auto;
    if (settings.updating && settingsDialog.open) settingsPoll = window.setTimeout(loadSettings, 600);
    update.disabled = settings.updating;
  } catch (error) {
    element('update-status').textContent = String(error);
    update.disabled = false;
  } finally {
    auto.disabled = false;
  }
}

element('new-button').onclick = () => {
  level.value = String(game?.level ?? 1500);
  color.value = game?.color ?? 'white';
  newDialog.showModal();
};
element('new-form').onsubmit = event => {
  event.preventDefault();
  void act('new', { color: color.value, level: Number(level.value) });
};
element('settings-button').onclick = () => {
  settingsDialog.showModal();
  void loadSettings();
};
retry.onclick = () => game && void act('retry', { id: game.id, ply: game.moves.length });
draw.onclick = () => game && void act('draw', { id: game.id, ply: game.moves.length });
update.onclick = () => void loadSettings('update', {});
auto.onchange = () => void loadSettings('settings', { auto: auto.checked });
settingsDialog.onclose = () => window.clearTimeout(settingsPoll);
document.querySelectorAll<HTMLButtonElement>('[data-close]').forEach(button => {
  button.onclick = () => button.closest('dialog')?.close();
});
void refresh();
