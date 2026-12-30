// The html kind: a sandboxed iframe with allow-scripts only. It never grants
// allow-same-origin or allow-top-navigation, so the document stays in an
// opaque origin and cannot reach the host page or navigate the frame's parent.
import {drawError, isAllowedUrl} from './util';

export function renderHtml(container: HTMLElement, data: Record<string, any>): void {
  if (typeof data.html !== 'string' && !isAllowedUrl(data.src)) {
    drawError(container, 'data.src is not an allowed URL');
    return;
  }
  const frame = document.createElement('iframe');
  frame.className = 'genui-viewer-html';
  frame.setAttribute('sandbox', 'allow-scripts');
  frame.setAttribute('referrerpolicy', 'no-referrer');
  const height = typeof data.height === 'number' ? data.height : 420;
  frame.style.width = '100%';
  frame.style.height = `${height}px`;
  frame.style.border = '0';
  if (typeof data.html === 'string') frame.srcdoc = data.html;
  else frame.src = data.src;
  container.append(frame);
}
