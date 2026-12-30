// Shared helpers for the genui/1 viewer adapters: the URL policy from
// docs/api/render-contract.schema.json and the one error-card renderer.
// Untrusted URL values are checked before they reach src/href/poster, and no
// adapter assigns markup with innerHTML except the sanitized Markdown output.

const URL_PATTERN = new RegExp(
  '^(https://[^\\s/]+([/?#][^\\s]*)?|data:image/[A-Za-z0-9.+-]+[;,:][^\\s]*|' +
  'http://(localhost|127\\.0\\.0\\.1|\\[::1\\])(:[0-9]+)?([/?#][^\\s]*)?)$',
);

const SVG_DATA_URL = /^data:image\/svg\+xml/i;

/**
 * True for https, data:image or http on localhost; everything else is out.
 * data:image/svg+xml is allowed only for img fields (allowSvg = true).
 */
export function isAllowedUrl(value: unknown, allowSvg = false): value is string {
  if (typeof value !== 'string' || !URL_PATTERN.test(value)) return false;
  if (!allowSvg && SVG_DATA_URL.test(value)) return false;
  return true;
}

/** Draw the inline error card; it always names the field that failed. */
export function drawError(container: HTMLElement, message: string): void {
  container.replaceChildren();
  const card = document.createElement('div');
  card.className = 'genui-viewer-error';
  card.setAttribute('role', 'alert');
  card.dataset.genuiError = '1';
  card.textContent = `Render error: ${message}`;
  container.append(card);
}
