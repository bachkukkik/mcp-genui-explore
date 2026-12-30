// The model kind: a labelled preview gallery, a facts table and a download link.
import {drawError, isAllowedUrl} from './util';

export function renderModel(container: HTMLElement, data: Record<string, any>): void {
  const previews: any[] = Array.isArray(data.previews) ? data.previews : [];
  for (let index = 0; index < previews.length; index += 1) {
    const preview = previews[index];
    if (!preview || typeof preview !== 'object' || !isAllowedUrl(preview.src, true)) {
      drawError(container, `data.previews[${index}].src is not an allowed URL`);
      return;
    }
  }
  const download = data.download && typeof data.download === 'object' ? data.download : null;
  if (download && !isAllowedUrl(download.href)) {
    drawError(container, 'data.download.href is not an allowed URL');
    return;
  }

  const wrap = document.createElement('div');
  wrap.className = 'genui-viewer-model';
  const gallery = document.createElement('div');
  gallery.className = 'genui-viewer-gallery';
  for (const preview of previews) {
    const figure = document.createElement('figure');
    figure.className = 'genui-viewer-preview';
    const image = document.createElement('img');
    image.src = preview.src;
    image.alt = typeof preview.label === 'string' ? preview.label : '';
    image.style.maxWidth = '100%';
    figure.append(image);
    if (typeof preview.label === 'string') {
      const caption = document.createElement('figcaption');
      caption.textContent = preview.label;
      figure.append(caption);
    }
    gallery.append(figure);
  }
  wrap.append(gallery);

  if (data.facts && typeof data.facts === 'object' && !Array.isArray(data.facts)) {
    const table = document.createElement('table');
    table.className = 'genui-viewer-facts';
    const body = document.createElement('tbody');
    for (const [key, value] of Object.entries(data.facts)) {
      const row = document.createElement('tr');
      const name = document.createElement('th');
      name.textContent = key;
      const cell = document.createElement('td');
      cell.textContent = String(value);
      row.append(name, cell);
      body.append(row);
    }
    table.append(body);
    wrap.append(table);
  }

  if (download) {
    const link = document.createElement('a');
    link.className = 'genui-viewer-download';
    link.href = download.href;
    link.rel = 'noopener noreferrer';
    link.textContent = typeof download.label === 'string' ? download.label : 'Download';
    wrap.append(link);
  }
  container.append(wrap);
}
