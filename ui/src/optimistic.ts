// The arithmetic behind a snappy card: what the surface data values are now,
// what a click is about to make them, how a burst of clicks becomes one call,
// and which authoritative patch is still safe to paint. Nothing here touches
// the DOM, the A2UI processor or the network, so `main.ts` stays the only place
// that paints and every rule below can be exercised straight from node.
//
// The only format written here is the one the server sends: an A2UI v1.0
// `updateDataModel` patch per leaf, exactly as `genui.CountUpdate` and
// `genui.MindlinkUpdate` build it. `messagesFrom` is the reading half: it
// knows every envelope those messages have arrived in.

/** The leaves both card kinds bind: a counter has one, a mind-link two. */
export interface CardValues {
  count?: number;
  left?: number;
  right?: number;
}

/** One action's local guess, shaped like the patch the server will return. */
export interface Prediction {
  surfaceId: string;
  messages: any[];
  values: CardValues;
}

export const PROTOCOL_VERSION = '1.0';

const LEAVES = ['count', 'left', 'right'] as const;
// A mind-link bump moves the named half and sets the other equal, so both
// values this renderer tracks are written from one click.
const SIDES = ['left', 'right'] as const;

function patch(surfaceId: string, path: string, value: number): any {
  return {version: PROTOCOL_VERSION, updateDataModel: {surfaceId, path, value}};
}

/** The leaf a path names, or '' for `/`, an unknown path and anything else. */
function leafOf(path: unknown): keyof CardValues | '' {
  if (typeof path !== 'string' || !path.startsWith('/')) return '';
  const key = path.slice(1);
  return LEAVES.includes(key as never) ? (key as keyof CardValues) : '';
}

function numbers(source: Record<string, unknown>): CardValues {
  const values: CardValues = {};
  for (const key of LEAVES) {
    const value = source[key];
    if (typeof value === 'number' && Number.isFinite(value)) values[key] = value;
  }
  return values;
}

/** Fold one message: `/` replaces the model, a leaf patch sets one value. */
function foldOne(values: CardValues, message: any): CardValues {
  const update = message?.updateDataModel;
  if (!update || typeof update !== 'object') return values;
  if (update.path === '/') {
    const value = update.value;
    if (!value || typeof value !== 'object' || Array.isArray(value)) return values;
    return numbers(value as Record<string, unknown>);
  }
  const leaf = leafOf(update.path);
  if (!leaf) return values;
  if (typeof update.value !== 'number' || !Number.isFinite(update.value)) return values;
  return {...values, [leaf]: update.value};
}

/**
 * The values a message list leaves behind. `createSurface` and
 * `updateComponents` carry no data, so a full card payload yields its one
 * `updateDataModel` root patch and nothing else.
 */
export function foldValues(values: CardValues, messages: readonly any[]): CardValues {
  let next = values;
  for (const message of messages) next = foldOne(next, message);
  return next;
}

/** The most one call may ask for: `step`'s `maximum` in the tool schema, and
 *  the bound `genui.CountFromContext` clamps to. */
export const MAX_STEP = 100;

/**
 * The step a click asks for, clamped exactly as `genui.CountFromContext`
 * clamps it: 1..100, and a step that is absent, unparseable or below one
 * counts one.
 */
function stepOf(context: Record<string, unknown>): number {
  const raw = context?.step;
  const parsed = typeof raw === 'number' ? raw : Number(String(raw));
  if (!Number.isInteger(parsed)) return 1;
  if (parsed < 1) return 1;
  if (parsed > MAX_STEP) return MAX_STEP;
  return parsed;
}

/**
 * The step a click adds to a coalescing window, or 0 for an action that may
 * never be coalesced. Only `increment` carries a step: a `bump` sets both
 * halves to one past their max, so two bumps are not one bump of two and each
 * keeps its own call.
 */
export function coalesceStep(context: Record<string, unknown>): number {
  return context?.op === 'increment' ? stepOf(context) : 0;
}

/** One more click's step added to a window, clamped as `predict` clamps it. */
export function addStep(total: number, context: Record<string, unknown>): number {
  return total + coalesceStep(context);
}

/** The step one call may carry, and the steps left over for the next one. */
export interface Batch {
  step: number;
  rest: number;
}

/**
 * Split a window's accumulated steps into the largest step one call may carry
 * and the remainder, which opens the next window. The server clamps `step` to
 * 1..100, so asking for more would be truncated into a call that moves the
 * count less than the clicks asked for; `step: 0` means there is nothing to
 * send.
 */
export function takeBatch(total: number): Batch {
  const steps = Math.floor(total);
  if (!(steps > 0)) return {step: 0, rest: 0};
  const step = Math.min(steps, MAX_STEP);
  return {step, rest: steps - step};
}

/**
 * What an action is about to do, or null when the local model cannot say —
 * an unknown op, a missing side, or a value this surface has never shown.
 * A null prediction predicts nothing and rolls back nothing.
 */
export function predict(
  values: CardValues,
  surfaceId: string,
  context: Record<string, unknown>,
): Prediction | null {
  if (!surfaceId) return null;
  const op = typeof context?.op === 'string' ? context.op : '';
  if (op === 'increment') {
    if (typeof values.count !== 'number') return null;
    const count = values.count + stepOf(context);
    return {surfaceId, messages: [patch(surfaceId, '/count', count)], values: {...values, count}};
  }
  if (op === 'bump') {
    const side = context?.side;
    if (side !== SIDES[0] && side !== SIDES[1]) return null;
    if (typeof values.left !== 'number' || typeof values.right !== 'number') return null;
    const moved = (side === SIDES[0] ? values.left : values.right) + 1;
    return {
      surfaceId,
      messages: [patch(surfaceId, '/left', moved), patch(surfaceId, '/right', moved)],
      values: {...values, left: moved, right: moved},
    };
  }
  return null;
}

/**
 * The authoritative messages that may be painted while `unresolved` clicks are
 * still in flight. A click paints its prediction before its own request leaves,
 * so an answer that is older than what is already on screen would be a visible
 * step backwards: those leaves are held back until nothing is in flight, and
 * the last answer to land then paints the server's truth.
 */
export function monotonic(
  messages: readonly any[],
  shown: CardValues,
  unresolved: number,
): any[] {
  if (unresolved <= 0) return [...messages];
  return messages.filter((message) => {
    const update = message?.updateDataModel;
    if (update?.path === '/') return rootNotBehind(update.value, shown);
    const leaf = leafOf(update?.path);
    if (!leaf || typeof update.value !== 'number') return true;
    const painted = shown[leaf];
    return typeof painted !== 'number' || update.value >= painted;
  });
}

/** A whole-model patch is a card redelivery: hold it back while any value in
 *  it is older than the one a waiting click already painted. */
function rootNotBehind(value: unknown, shown: CardValues): boolean {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return true;
  const source = value as Record<string, unknown>;
  return LEAVES.every((key) => {
    const incoming = source[key];
    const painted = shown[key];
    if (typeof incoming !== 'number' || typeof painted !== 'number') return true;
    return incoming >= painted;
  });
}

/**
 * The patches that put the last confirmed values back on screen: a refused
 * click must end up showing the server's truth, not its own prediction.
 */
export function restore(surfaceId: string, truth: CardValues, shown: CardValues): any[] {
  const messages: any[] = [];
  for (const key of LEAVES) {
    const value = truth[key];
    if (typeof value !== 'number' || shown[key] === value) continue;
    messages.push(patch(surfaceId, `/${key}`, value));
  }
  return messages;
}

/** The MIME type an A2UI resource item inside a CallToolResult carries. */
export const A2UI_MIME = 'application/a2ui+json';

// claude.ai flattens an EmbeddedResource into a text item: the payload arrives
// as "[Resource from <server> at <uri>] <json>" with the resource item removed.
const RESOURCE_PREFIX = /^\[Resource from .*? at a2ui:\/\/[^\]\s]*\]\s*/;

/** A JSON array out of a text field, or [] for anything else. */
export function parseJsonArray(text: unknown): any[] {
  if (typeof text !== 'string') return [];
  try {
    const parsed = JSON.parse(text);
    return Array.isArray(parsed) ? parsed : [];
  } catch {
    return [];
  }
}

function looksLikeA2UI(messages: any[]): boolean {
  return (
    messages.length > 0 &&
    messages.every((message) => message && typeof message === 'object' && 'version' in message)
  );
}

/** Pull A2UI messages out of a CallToolResult or our HTTP envelope. */
export function messagesFrom(payload: any): any[] {
  if (!payload) return [];
  if (Array.isArray(payload)) return payload;
  if (Array.isArray(payload.a2ui)) return payload.a2ui;
  if (Array.isArray(payload.messages)) return payload.messages;
  // structuredContent is the only shape claude.ai forwards unflattened.
  if (Array.isArray(payload.structuredContent?.a2ui)) {
    return payload.structuredContent.a2ui;
  }
  // An intact resource item: Open WebUI forwards it as-is.
  for (const item of payload.content ?? []) {
    if (item?.type === 'resource' && item?.resource?.mimeType === A2UI_MIME) {
      const messages = parseJsonArray(item.resource.text);
      if (messages.length > 0) return messages;
    }
  }
  // The flattened text item: strip the host's prefix, then parse.
  for (const item of payload.content ?? []) {
    if (item?.type !== 'text' || typeof item.text !== 'string') continue;
    const messages = parseJsonArray(item.text.replace(RESOURCE_PREFIX, ''));
    if (looksLikeA2UI(messages)) return messages;
  }
  return [];
}

/** First text item of a CallToolResult, or a JSON error body, as one line. */
export function errorText(payload: any, fallback: string): string {
  for (const item of payload?.content ?? []) {
    if (item?.type === 'text' && typeof item.text === 'string' && item.text.trim()) {
      return item.text.trim();
    }
  }
  if (typeof payload?.error === 'string' && payload.error.trim()) {
    let text = payload.error.trim();
    if (typeof payload.app === 'string' && typeof payload.action === 'string') {
      text += `: ${payload.app}.${payload.action}`;
    }
    if (typeof payload.required_role === 'string' && payload.required_role) {
      text += ` needs role ${payload.required_role}`;
    }
    return text;
  }
  return fallback;
}

/** The surface a whole payload targets: its first message that names one. */
export function batchSurfaceId(messages: readonly any[], fallback: string): string {
  for (const message of messages) {
    const id = message?.updateDataModel?.surfaceId
      ?? message?.createSurface?.surfaceId
      ?? message?.updateComponents?.surfaceId;
    if (typeof id === 'string' && id) return id;
  }
  return fallback;
}
