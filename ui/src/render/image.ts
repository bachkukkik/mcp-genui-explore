// The image kind: one img, object-fit from data.fit.
import {drawError, isAllowedUrl} from './util';

export function renderImage(container: HTMLElement, data: Record<string, any>): void {
  if (!isAllowedUrl(data.src, true)) {
    drawError(container, 'data.src is not an allowed URL');
    return;
  }
  const image = document.createElement('img');
  image.className = 'genui-viewer-image';
  image.src = data.src;
  image.alt = typeof data.alt === 'string' ? data.alt : '';
  image.style.maxWidth = '100%';
  image.style.objectFit = data.fit === 'cover' ? 'cover' : 'contain';
  container.append(image);
}
