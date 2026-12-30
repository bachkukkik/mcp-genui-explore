// The markdown kind. @a2ui/markdown-it runs markdown-it with its default
// html:false, so raw HTML stays text, then sanitizes through DOMPurify before
// the result reaches this sink.
import {renderMarkdown} from '@a2ui/markdown-it';
import {drawError} from './util';

export function renderMarkdownView(container: HTMLElement, data: Record<string, any>): void {
  if (typeof data.markdown !== 'string') {
    drawError(container, 'data.markdown must be a string');
    return;
  }
  void renderMarkdown(data.markdown)
    .then((html) => {
      const root = document.createElement('div');
      root.className = 'genui-viewer-markdown';
      root.innerHTML = html;
      container.append(root);
    })
    .catch((err: unknown) => {
      const message = err instanceof Error ? err.message : String(err);
      drawError(container, `data.markdown: ${message}`);
    });
}
