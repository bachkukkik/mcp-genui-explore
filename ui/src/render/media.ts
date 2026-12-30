// The media kind: a video or audio element with controls on and no autoplay.
import {drawError, isAllowedUrl} from './util';

export function renderMedia(container: HTMLElement, data: Record<string, any>): void {
  if (!isAllowedUrl(data.src)) {
    drawError(container, 'data.src is not an allowed URL');
    return;
  }
  if (data.poster !== undefined && !isAllowedUrl(data.poster)) {
    drawError(container, 'data.poster is not an allowed URL');
    return;
  }
  const audio = data.type === 'audio';
  const node = audio ? document.createElement('audio') : document.createElement('video');
  node.className = 'genui-viewer-media';
  node.controls = true;
  node.autoplay = false;
  node.src = data.src;
  if (node instanceof HTMLVideoElement && typeof data.poster === 'string') {
    node.poster = data.poster;
  }
  container.append(node);
}
