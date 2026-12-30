// One renderer, two mounting modes:
//   * inside an MCP host  — the HTML is served as `ui://genui/card` and
//     (text/html;profile=mcp-app); the MCP Apps `App` handshake delivers the
//     tool result and button actions go back out as `tools/call`.
//   * standalone at `/`   — no host parent, so the card is an INSTANCE read
//     from `GET /api/genui/instances/{id}`, actions POST to .../action, and
//     `GET .../events` pushes a change made in another tab.
import {html, render} from 'lit';
import {A2uiSurface} from '@a2ui/lit';
import {MessageProcessor} from '@a2ui/web_core';
import {registerUniversalElement} from '@a2ui/web_core/universal';
import {basicCatalog, setMarkdownRenderer} from '@a2ui/web_core/catalogs/basic/v1';
import {renderMarkdown} from '@a2ui/markdown-it';
import {App, PostMessageTransport} from '@modelcontextprotocol/ext-apps';
import {renderShell} from './shell';
import {mountGallery} from './gallery';
import {bindA2uiRenderer, drawError, readPayload, renderEnvelope} from './render';
import {
  addStep,
  batchSurfaceId,
  coalesceStep,
  errorText,
  foldValues,
  messagesFrom,
  monotonic,
  parseJsonArray,
  predict,
  restore,
  takeBatch,
  type CardValues,
  type Prediction,
} from './optimistic';

// Both card kinds have their own surface id; the same bundle draws either.
const SURFACE_IDS = new Set(['genui_card', 'genui_mindlink']);
const HANDSHAKE_TIMEOUT_MS = 3000;
// Standalone only: the instance this page is attached to, remembered across a
// reload. Session storage is a try/catch surface because a host sandbox can be
// opaque-origin.
const INSTANCE_KEY = 'genui.instance';
const KIND_KEY = 'genui.kind';
const MIND_LINK_HINT = 'open this page in another tab with the same ?instance= '
  + 'to link them; in chat ask for show_genui_card or show_mindlink_card with '
  + 'that instance; in Slack use /genui show <instance>.';

setMarkdownRenderer(renderMarkdown);

// Neither package registers its custom elements on import: the surface tag
// stays an inert unknown element (and renders nothing) until both happen.
if (!customElements.get('a2ui-surface')) {
  customElements.define('a2ui-surface', A2uiSurface);
}
for (const component of basicCatalog.components.values()) {
  registerUniversalElement(component as never);
}

// The frame goes up before queries: renderShell adopts index.html's mount
// points and returns the content slot, so selectors below resolve in place.
const hosted = window.parent !== window;
const appRoot = document.querySelector<HTMLElement>('#app-root')!;
const shellContent = renderShell(appRoot, {hosted});

const root = shellContent.querySelector<HTMLElement>('#surface-root')!;
let view = root;
const statusEl = shellContent.querySelector<HTMLElement>('#status')!;
const toolbarEl = shellContent.querySelector<HTMLElement>('#standalone-toolbar')!;
const metaEl = shellContent.querySelector<HTMLElement>('#instance-meta')!;

let app: App | undefined;
let surface: {id: string} | undefined;
let instance = '';
let stream: EventSource | undefined;

function setStatus(text: string) {
  statusEl.classList.remove('status-error');
  statusEl.textContent = text;
}

// Action denials render here: the host's tool error / HTTP error body is shown
// as plain text, never markup, and no A2UI payload from that result is applied.
function setStatusError(text: string) {
  statusEl.classList.add('status-error');
  statusEl.textContent = text;
}

function clearStatusError() {
  if (statusEl.classList.contains('status-error')) setStatus('');
}

function remember(key: string, value: string) {
  try {
    sessionStorage.setItem(key, value);
  } catch {
    // Opaque-origin sandbox: the URL query is the only memory this page has.
  }
}

function recall(key: string): string {
  try {
    return sessionStorage.getItem(key) ?? '';
  } catch {
    return '';
  }
}

function forget(key: string) {
  try {
    sessionStorage.removeItem(key);
  } catch {
    // Nothing to forget when storage is unavailable.
  }
}

// No token in this mode: the browser holds the PocketBase session in an
// HttpOnly cookie, so a same-origin fetch carries it. A 401 means the cookie
// is absent or expired, and the only useful control is /login.
function showLogin(message: string) {
  setStatus(`${message} `);
  const link = document.createElement('a');
  link.href = '/login?next=/';
  link.textContent = 'Sign in';
  statusEl.append(link);
}

function paint() {
  render(html`<a2ui-surface .surface=${surface}></a2ui-surface>`, view);
}

// What each surface is showing right now, and the last values the server
// confirmed for it. A click paints its prediction into `shown` before the
// request leaves, so `confirmed` is the only value a rollback can trust.
const shown = new Map<string, CardValues>();
const confirmed = new Map<string, CardValues>();
// Open windows and in-flight calls that have not settled, per surface: one
// unit per window, never per click. While any is unresolved, an authoritative
// value older than what is on screen is not painted.
const pending = new Map<string, number>();
// One transport at a time, in click order: a slow first answer can never
// overwrite the number a later click already showed.
let actionQueue: Promise<void> = Promise.resolve();

// How long a counter click waits for its neighbours before one call carries
// the burst: long enough to absorb a double-click, short enough that a burst
// of taps is still one intention.
const WINDOW_MS = 150;

// The step window open on one instance: the steps accumulated since its first
// click, the click shape that opened it, and the timer that will close it.
interface StepWindow {
  surfaceId: string;
  name: string;
  context: any;
  steps: number;
  timer: ReturnType<typeof setTimeout>;
}
const windows = new Map<string, StepWindow>();

function valuesOf(map: Map<string, CardValues>, surfaceId: string): CardValues {
  return map.get(surfaceId) ?? {};
}

function pendingOf(surfaceId: string): number {
  return pending.get(surfaceId) ?? 0;
}

/** Add one click to the in-flight count of its surface, or retire one. */
function track(surfaceId: string, delta: number) {
  const next = Math.max(0, pendingOf(surfaceId) + delta);
  if (next === 0) pending.delete(surfaceId);
  else pending.set(surfaceId, next);
}

function paintMessages(messages: any[]) {
  processor.processMessages(messages);
}

/**
 * Paint server truth for one payload: remember it as confirmed, then apply
 * only the part that does not step a value back behind a click still in
 * flight. The held-back leaves arrive again in the next answer.
 */
function applyAuthoritative(messages: any[], fallbackSurface: string) {
  if (messages.length === 0) return;
  const surfaceId = batchSurfaceId(messages, fallbackSurface);
  confirmed.set(surfaceId, foldValues(valuesOf(confirmed, surfaceId), messages));
  const safe = monotonic(messages, valuesOf(shown, surfaceId), pendingOf(surfaceId));
  if (safe.length > 0) {
    shown.set(surfaceId, foldValues(valuesOf(shown, surfaceId), safe));
    paintMessages(safe);
  }
  setStatus(safe.length === messages.length
    ? `${messages.length} A2UI message(s) applied`
    : `${safe.length} of ${messages.length} A2UI message(s) applied; the rest await a click`);
}

async function applyMessages(messages: any[]) {
  applyAuthoritative(messages, surface?.id ?? '');
}

async function ingest(payload: any) {
  const envelope = readPayload(payload);
  if (!envelope) return applyMessages(messagesFrom(payload));
  renderEnvelope(root, envelope);
}

/** The instance an action belongs to: the one its context names, else ours. */
function actionInstance(context: any): string {
  return typeof context?.instance === 'string' && context.instance ? context.instance : instance;
}

/** Put the last confirmed values back on screen after a refused click. A
 *  refused batch also drops its instance's unsent steps: those clicks were
 *  refused and must not be resent. */
function rollback(prediction: Prediction | null, target: string) {
  dropWindow(target);
  if (!prediction) return;
  const {surfaceId} = prediction;
  const messages = restore(surfaceId, valuesOf(confirmed, surfaceId), valuesOf(shown, surfaceId));
  if (messages.length === 0) return;
  shown.set(surfaceId, foldValues(valuesOf(shown, surfaceId), messages));
  paintMessages(messages);
}

/**
 * One click. The local prediction is painted before the transport is even
 * looked at, so the number moves on the next frame; the answer then reconciles
 * through `applyAuthoritative` and cannot repaint an older value.
 */
function handleAction(action: any): Promise<void> {
  const context = action.context ?? {};
  const surfaceId = typeof action.surfaceId === 'string' && action.surfaceId
    ? action.surfaceId
    : surface?.id ?? '';
  const before = valuesOf(shown, surfaceId);
  const prediction = predict(before, surfaceId, context);
  if (prediction) {
    shown.set(surfaceId, prediction.values);
    try {
      paintMessages(prediction.messages);
    } catch (err: any) {
      shown.set(surfaceId, before);
      setStatusError(`action failed: ${err?.message ?? String(err)}`);
      return Promise.resolve();
    }
  }
  // A counter click is one step of a burst: it waits for the window that will
  // carry the whole burst. Everything else — a bump, an op the local model
  // cannot predict — keeps its own call, in click order.
  if (prediction && coalesceStep(context) > 0) {
    return hold(action, context, surfaceId);
  }
  if (prediction) track(surfaceId, 1);
  const settled = actionQueue
    .then(() => sendAction(action, context, prediction))
    .catch((err: any) => setStatusError(`action failed: ${err?.message ?? String(err)}`));
  actionQueue = settled;
  return settled;
}

/** Hold a click for its instance's window: painted now, sent with the rest. */
function hold(action: any, context: any, surfaceId: string): Promise<void> {
  const target = actionInstance(context);
  const open = windows.get(target);
  if (open) {
    open.steps = addStep(open.steps, context);
    return Promise.resolve();
  }
  const steps = addStep(0, context);
  openWindow(target, {surfaceId, name: action.name, context, steps});
  return Promise.resolve();
}

/** Arm a window: it closes WINDOW_MS after it opened, however many clicks. */
function openWindow(target: string, win: Omit<StepWindow, 'timer'>) {
  track(win.surfaceId, 1);
  const timer = setTimeout(() => flushWindow(target), WINDOW_MS);
  windows.set(target, {...win, timer});
}

/** Forget an instance's unsent steps: a refused batch is never resent. */
function dropWindow(target: string) {
  const win = windows.get(target);
  if (!win) return;
  clearTimeout(win.timer);
  windows.delete(target);
  track(win.surfaceId, -1);
}

/**
 * Close one instance's window: one call carries every click it accumulated. A
 * total above the schema maximum sends that maximum and opens the next window
 * with the remainder, because a second call now would defeat the coalescing.
 */
function flushWindow(target: string): void {
  const win = windows.get(target);
  if (!win) return;
  windows.delete(target);
  const {step, rest} = takeBatch(win.steps);
  if (rest > 0) openWindow(target, {...win, steps: rest});
  const context = {...win.context, instance: target, step};
  // A batch stands for every click in its window, so it is one unresolved
  // click: an empty prediction only names the surface a refusal restores.
  const waiting = {surfaceId: win.surfaceId, messages: [], values: {}};
  actionQueue = actionQueue
    .then(() => sendAction({name: win.name}, context, waiting))
    .catch((err: any) => {
      dropWindow(target);
      setStatusError(`action failed: ${err?.message ?? String(err)}`);
    });
}

/** The transport half of a click: host `tools/call`, or the standalone POST. */
async function sendAction(
  action: any,
  context: any,
  prediction: Prediction | null,
): Promise<void> {
  const target = actionInstance(context);
  const surfaceId = prediction?.surfaceId
    || (typeof action.surfaceId === 'string' ? action.surfaceId : surface?.id ?? '');
  let counted = prediction !== null;
  // The window or click stops being unresolved before its own answer paints,
  // so the monotonic guard only speaks for what is still waiting.
  const settle = () => {
    if (!counted) return;
    counted = false;
    track(surfaceId, -1);
  };
  try {
    if (app) {
      const result = await app.callServerTool({name: action.name, arguments: context});
      settle();
      if (result?.isError) {
        rollback(prediction, target);
        setStatusError(errorText(result, 'action failed'));
        return;
      }
      clearStatusError();
      applyAuthoritative(messagesFrom(result), surfaceId);
      return;
    }
    if (!target) {
      settle();
      rollback(prediction, target);
      setStatusError('this card is not attached to an instance');
      return;
    }
    const res = await fetch(`/api/genui/instances/${encodeURIComponent(target)}/action`, {
      method: 'POST',
      credentials: 'same-origin',
      headers: {'content-type': 'application/json'},
      body: JSON.stringify(context),
    });
    settle();
    if (res.status === 401) {
      rollback(prediction, target);
      showLogin('Sign-in required.');
      return;
    }
    if (!res.ok) {
      const body = await readJson(res);
      rollback(prediction, target);
      setStatusError(errorText(body, `action failed: HTTP ${res.status}`));
      return;
    }
    clearStatusError();
    applyAuthoritative(messagesFrom(await readJson(res)), surfaceId);
  } catch (err: any) {
    settle();
    rollback(prediction, target);
    setStatusError(`action failed: ${err?.message ?? String(err)}`);
  }
}

const processor = new MessageProcessor(
  [basicCatalog],
  (action) => handleAction(action),
  {
    version: '1.0',
    errorHandler: (e: any) => {
      console.error('[a2ui]', e);
      setStatus(`renderer error: ${e?.message ?? JSON.stringify(e)}`);
    },
  },
);

processor.onSurfaceCreated((created: {id: string}) => {
  if (!SURFACE_IDS.has(created.id)) return;
  surface = created;
  paint();
});

bindA2uiRenderer((el, data) => {
  view = el;
  applyMessages([...(data.a2ui ?? []), ...(data.patch ?? [])])
    .catch((e: any) => drawError(el, `a2ui: ${e?.message ?? e}`));
});

/** Show which card this page is attached to, and how to link another tab. */
function showInstanceLine() {
  if (hosted) return;
  metaEl.textContent = '';
  if (!instance) {
    metaEl.hidden = true;
    return;
  }
  const id = document.createElement('code');
  id.textContent = instance;
  const hint = document.createElement('span');
  hint.textContent = MIND_LINK_HINT;
  metaEl.append('Instance ', id, ' — ', hint);
  metaEl.hidden = false;
}

/** Adopt an instance id and kind: URL query, memory and storage agree. */
function adoptInstance(id: string, kind: string) {
  instance = id;
  remember(INSTANCE_KEY, id);
  remember(KIND_KEY, kind);
  const url = new URL(window.location.href);
  url.searchParams.set('instance', id);
  url.searchParams.set('kind', kind);
  window.history.replaceState(null, '', url);
  showInstanceLine();
}

async function readJson(res: Response): Promise<any> {
  try {
    return await res.json();
  } catch {
    return undefined;
  }
}

/** Create a card of `kind` and switch this page to it. */
async function createInstance(kind: string) {
  const res = await fetch('/api/genui/instances', {
    method: 'POST',
    credentials: 'same-origin',
    headers: {'content-type': 'application/json'},
    body: JSON.stringify({kind}),
  });
  if (res.status === 401) {
    showLogin('Sign-in required.');
    return;
  }
  if (!res.ok) {
    const body = await readJson(res);
    setStatusError(errorText(body, `cannot create card: HTTP ${res.status}`));
    return;
  }
  const payload = await readJson(res);
  const id = typeof payload?.instance === 'string' ? payload.instance : '';
  if (!id) {
    setStatusError('cannot create card: the server returned no instance');
    return;
  }
  clearStatusError();
  adoptInstance(id, typeof payload?.kind === 'string' ? payload.kind : kind);
  await applyMessages(messagesFrom(payload));
  openStream();
}

/** Read the card this page is attached to, or start a new one. */
async function loadInstance() {
  const res = await fetch(`/api/genui/instances/${encodeURIComponent(instance)}`, {
    credentials: 'same-origin',
  });
  if (res.status === 401) {
    showLogin('Sign-in required.');
    return;
  }
  if (res.status === 404) {
    // A stale id from another deployment: start clean rather than render
    // nothing.
    forget(INSTANCE_KEY);
    forget(KIND_KEY);
    instance = '';
    showInstanceLine();
    await createInstance('counter');
    return;
  }
  if (!res.ok) throw new Error(`card fetch failed: HTTP ${res.status}`);
  const payload = await readJson(res);
  if (typeof payload?.kind === 'string') remember(KIND_KEY, payload.kind);
  showInstanceLine();
  await applyMessages(messagesFrom(payload));
  openStream();
}

/** Follow this instance's server-pushed changes (another tab, another click). */
function openStream() {
  if (hosted || !instance) return;
  stream?.close();
  const url = `/api/genui/instances/${encodeURIComponent(instance)}/events`;
  const source = new EventSource(url);
  source.addEventListener('a2ui', (event) => {
    const messages = parseJsonArray((event as MessageEvent).data);
    if (messages.length > 0) void applyMessages(messages);
  });
  stream = source;
}

function addToolbarButton(label: string, kind: string) {
  const button = document.createElement('button');
  button.type = 'button';
  button.textContent = label;
  button.addEventListener('click', () => void createInstance(kind));
  toolbarEl.append(button);
}

function startStandalone() {
  const params = new URLSearchParams(window.location.search);
  const fromUrl = (params.get('instance') ?? '').trim();
  const kindFromUrl = (params.get('kind') ?? '').trim();
  // The gallery is a picker over kinds the server reports; it paints its own
  // pending state and fills in asynchronously, so the card never waits on it.
  const gallery = shellContent.querySelector<HTMLElement>('#gallery');
  if (gallery) mountGallery(gallery);
  if (fromUrl) {
    instance = fromUrl;
    adoptInstance(fromUrl, kindFromUrl || recall(KIND_KEY) || 'counter');
  } else if (kindFromUrl) {
    instance = '';
  } else {
    instance = recall(INSTANCE_KEY);
    if (instance) adoptInstance(instance, recall(KIND_KEY) || 'counter');
  }
  toolbarEl.hidden = false;
  addToolbarButton('New counter card', 'counter');
  addToolbarButton('New mind-link card', 'mindlink');
  showInstanceLine();
  if (instance) {
    void loadInstance().catch((err: any) => setStatus(`cannot load card: ${err.message}`));
    return;
  }
  void createInstance(kindFromUrl || 'counter');
}

function withTimeout<T>(promise: Promise<T>, ms: number): Promise<T> {
  return Promise.race([
    promise,
    new Promise<T>((_, reject) =>
      setTimeout(() => reject(new Error(`timeout after ${ms}ms`)), ms),
    ),
  ]);
}

async function start() {
  if (hosted) {
    app = new App(
      {name: 'genui-explorer-app', version: '0.1.0'},
      // Actions leave the frame as tools/call; without the declared tools
      // capability the client library refuses to send them.
      {tools: {}},
      {autoResize: true},
    );
    app.ontoolresult = (result: any) => void ingest(result);
    try {
      await withTimeout(
        app.connect(new PostMessageTransport(window.parent, window.parent)),
        HANDSHAKE_TIMEOUT_MS,
      );
      setStatus('connected to MCP host');
      // Hosted frames are opaque-origin srcdoc documents: a relative URL has
      // no base to resolve against, so HTTP and EventSource are
      // standalone-only and the host owns data delivery.
      return;
    } catch (err) {
      console.warn('[genui] MCP handshake failed:', err);
      app = undefined;
      setStatus('MCP host handshake failed');
      return;
    }
  }
  try {
    startStandalone();
  } catch (err: any) {
    setStatus(`cannot load card: ${err.message}`);
  }
}

// Small debug handle: the renderer owns the DOM, so a browser console needs a
// way in when a surface silently stays empty.
(window as any).__genui = {processor, ingest, getSurface: () => surface, getInstance: () => instance};

void start();
