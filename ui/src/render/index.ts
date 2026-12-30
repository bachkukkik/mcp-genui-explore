// The genui/1 viewer: payload reading order, envelope validation and the
// per-kind adapter registry. main.ts calls readPayload and renderEnvelope; a
// legacy card payload returns null here and stays on the old A2UI path.
import {bindA2uiRenderer, renderA2ui} from './a2ui';
import {renderHtml} from './html';
import {renderImage} from './image';
import {renderMarkdownView} from './markdown';
import {renderMedia} from './media';
import {renderModel} from './model';
import {drawError, isAllowedUrl} from './util';

export {bindA2uiRenderer, drawError};

const KINDS = ['a2ui', 'html', 'image', 'media', 'model', 'markdown'] as const;

export type Kind = (typeof KINDS)[number];

export interface Envelope {
  genui?: unknown;
  kind?: unknown;
  title?: unknown;
  data?: unknown;
  [key: string]: unknown;
}

type Adapter = (container: HTMLElement, data: Record<string, any>) => void;

const ADAPTERS: Record<Kind, Adapter> = {
  a2ui: renderA2ui,
  html: renderHtml,
  image: renderImage,
  media: renderMedia,
  model: renderModel,
  markdown: renderMarkdownView,
};

const ENVELOPE_KEYS = new Set(['genui', 'kind', 'title', 'data']);

function isObject(value: unknown): value is Record<string, any> {
  return !!value && typeof value === 'object' && !Array.isArray(value);
}

function has(object: Record<string, any>, key: string): boolean {
  return Object.prototype.hasOwnProperty.call(object, key);
}

function extraField(object: Record<string, any>, allowed: Set<string>, prefix: string): string | null {
  for (const key of Object.keys(object)) {
    if (!allowed.has(key)) return `${prefix}${key} is not a contract field`;
  }
  return null;
}

function looksLikeEnvelope(value: unknown): value is Envelope {
  return isObject(value) && has(value, 'genui');
}

function parseEnvelopeText(raw: string): Envelope | null {
  const text = raw.trim();
  const candidates = [text];
  const stripped = text.replace(/^\[Resource from [^\]]*\]\s*/, '');
  if (stripped !== text) candidates.push(stripped);
  for (const candidate of candidates) {
    try {
      const parsed = JSON.parse(candidate);
      if (looksLikeEnvelope(parsed)) return parsed;
    } catch {
      // Not JSON in this carrier: try the next candidate.
    }
  }
  return null;
}

/**
 * The one reading order from PRD 19: structuredContent, then a resource item's
 * resource.text, then a text item's text. A payload with no envelope returns
 * null so the caller treats it as today's card payload.
 */
export function readPayload(payload: any): Envelope | null {
  if (!isObject(payload)) return null;
  if (looksLikeEnvelope(payload.structuredContent)) return payload.structuredContent;
  const content: any[] = Array.isArray(payload.content) ? payload.content : [];
  for (const item of content) {
    if (!isObject(item) || item.type !== 'resource') continue;
    if (!isObject(item.resource) || typeof item.resource.text !== 'string') continue;
    const envelope = parseEnvelopeText(item.resource.text);
    if (envelope) return envelope;
  }
  for (const item of content) {
    if (!isObject(item) || item.type !== 'text' || typeof item.text !== 'string') continue;
    const envelope = parseEnvelopeText(item.text);
    if (envelope) return envelope;
  }
  return null;
}

function validateA2ui(data: Record<string, any>): string | null {
  const extra = extraField(data, new Set(['a2ui', 'patch']), 'data.');
  if (extra) return extra;
  if (!Array.isArray(data.a2ui) || data.a2ui.some((item) => !isObject(item))) {
    return 'data.a2ui must be an array of objects';
  }
  if (data.patch !== undefined &&
      (!Array.isArray(data.patch) || data.patch.some((item: unknown) => !isObject(item)))) {
    return 'data.patch must be an array of objects';
  }
  return null;
}

function validateHtml(data: Record<string, any>): string | null {
  const extra = extraField(data, new Set(['html', 'src', 'height']), 'data.');
  if (extra) return extra;
  const hasHtml = has(data, 'html');
  const hasSrc = has(data, 'src');
  if (hasHtml && hasSrc) return 'data.html must not be combined with data.src';
  if (!hasHtml && !hasSrc) return 'data.html or data.src is required';
  if (hasHtml && typeof data.html !== 'string') return 'data.html must be a string';
  if (hasSrc && !isAllowedUrl(data.src)) return 'data.src is not an allowed URL';
  if (data.height !== undefined &&
      (typeof data.height !== 'number' || !Number.isInteger(data.height) ||
       data.height < 60 || data.height > 2000)) {
    return 'data.height must be an integer between 60 and 2000';
  }
  return null;
}

function validateImage(data: Record<string, any>): string | null {
  const extra = extraField(data, new Set(['src', 'alt', 'fit']), 'data.');
  if (extra) return extra;
  if (!isAllowedUrl(data.src, true)) return 'data.src is not an allowed URL';
  if (data.alt !== undefined && typeof data.alt !== 'string') return 'data.alt must be a string';
  if (data.fit !== undefined && data.fit !== 'contain' && data.fit !== 'cover') {
    return 'data.fit must be contain or cover';
  }
  return null;
}

function validateMedia(data: Record<string, any>): string | null {
  const extra = extraField(data, new Set(['src', 'type', 'poster']), 'data.');
  if (extra) return extra;
  if (!isAllowedUrl(data.src)) return 'data.src is not an allowed URL';
  if (data.type !== 'video' && data.type !== 'audio') {
    return 'data.type must be video or audio';
  }
  if (data.poster !== undefined && !isAllowedUrl(data.poster)) {
    return 'data.poster is not an allowed URL';
  }
  return null;
}

function validateModel(data: Record<string, any>): string | null {
  const extra = extraField(data, new Set(['previews', 'download', 'facts']), 'data.');
  if (extra) return extra;
  if (!Array.isArray(data.previews) || data.previews.length < 1 || data.previews.length > 12) {
    return 'data.previews must contain 1 to 12 items';
  }
  for (let index = 0; index < data.previews.length; index += 1) {
    const preview = data.previews[index];
    const prefix = `data.previews[${index}].`;
    if (!isObject(preview)) return `data.previews[${index}] must be an object`;
    const previewExtra = extraField(preview, new Set(['src', 'label']), prefix);
    if (previewExtra) return previewExtra;
    if (!isAllowedUrl(preview.src, true)) return `${prefix}src is not an allowed URL`;
    if (preview.label !== undefined && typeof preview.label !== 'string') {
      return `${prefix}label must be a string`;
    }
  }
  if (data.download !== undefined) {
    const download = data.download;
    if (!isObject(download)) return 'data.download must be an object';
    const downloadExtra = extraField(download, new Set(['href', 'label', 'bytes']), 'data.download.');
    if (downloadExtra) return downloadExtra;
    if (!isAllowedUrl(download.href)) return 'data.download.href is not an allowed URL';
    if (download.label !== undefined && typeof download.label !== 'string') {
      return 'data.download.label must be a string';
    }
    if (download.bytes !== undefined &&
        (typeof download.bytes !== 'number' || !Number.isInteger(download.bytes) ||
         download.bytes < 0)) {
      return 'data.download.bytes must be a non-negative integer';
    }
  }
  if (data.facts !== undefined) {
    if (!isObject(data.facts)) return 'data.facts must be an object';
    for (const [key, value] of Object.entries(data.facts)) {
      const kind = typeof value;
      if ((kind !== 'string' && kind !== 'number' && kind !== 'boolean') ||
          (kind === 'number' && !Number.isFinite(value))) {
        return `data.facts.${key} must be a string, number or boolean`;
      }
    }
  }
  return null;
}

function validateMarkdown(data: Record<string, any>): string | null {
  const extra = extraField(data, new Set(['markdown']), 'data.');
  if (extra) return extra;
  if (typeof data.markdown !== 'string') return 'data.markdown must be a string';
  if ([...data.markdown].length > 100000) {
    return 'data.markdown exceeds 100000 characters';
  }
  return null;
}

function validateData(kind: Kind, data: Record<string, any>): string | null {
  switch (kind) {
    case 'a2ui': return validateA2ui(data);
    case 'html': return validateHtml(data);
    case 'image': return validateImage(data);
    case 'media': return validateMedia(data);
    case 'model': return validateModel(data);
    case 'markdown': return validateMarkdown(data);
    default: return `kind is unknown: ${String(kind)}`;
  }
}

/** Validate one envelope against the contract; a string names the bad field. */
export function validateEnvelope(value: unknown): string | null {
  if (!isObject(value)) return 'envelope must be an object';
  if (!has(value, 'genui') || value.genui !== 1) return 'genui must be 1';
  if (!has(value, 'kind')) return 'kind is required';
  if (typeof value.kind !== 'string' || !(KINDS as readonly string[]).includes(value.kind)) {
    return `kind must be one of ${KINDS.join(', ')}`;
  }
  if (value.title !== undefined &&
      (typeof value.title !== 'string' || [...value.title].length > 200)) {
    return 'title must be a string of at most 200 characters';
  }
  const extra = extraField(value, ENVELOPE_KEYS, '');
  if (extra) return extra;
  if (!has(value, 'data') || !isObject(value.data)) return 'data must be an object';
  return validateData(value.kind as Kind, value.data);
}

/** Validate and draw one envelope into the container; invalid data draws an error card. */
export function renderEnvelope(container: HTMLElement, value: unknown): void {
  const problem = validateEnvelope(value);
  if (problem) {
    drawError(container, problem);
    return;
  }
  const envelope = value as Envelope & {kind: Kind; data: Record<string, any>};
  const adapter = ADAPTERS[envelope.kind];
  if (!adapter) {
    drawError(container, `kind is unknown: ${String(envelope.kind)}`);
    return;
  }
  container.replaceChildren();
  const wrap = document.createElement('div');
  wrap.className = 'genui-viewer-envelope';
  wrap.dataset.kind = envelope.kind;
  if (typeof envelope.title === 'string' && envelope.title) {
    const title = document.createElement('h2');
    title.className = 'genui-viewer-title';
    title.textContent = envelope.title;
    wrap.append(title);
  }
  const body = document.createElement('div');
  body.className = 'genui-viewer-body';
  wrap.append(body);
  container.append(wrap);
  try {
    adapter(body, envelope.data);
  } catch (err: unknown) {
    const message = err instanceof Error ? err.message : String(err);
    drawError(container, `${envelope.kind}: ${message}`);
  }
}
