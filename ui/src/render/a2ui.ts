// The a2ui kind delegates to the existing A2UI runtime in main.ts. main.ts
// binds the callback after it creates the MessageProcessor, so the legacy
// card path and the envelope path share one renderer and one action handler.
import {drawError} from './util';

export type A2uiRenderer = (container: HTMLElement, data: Record<string, any>) => void;

let bound: A2uiRenderer | null = null;

export function bindA2uiRenderer(render: A2uiRenderer): void {
  bound = render;
}

export function renderA2ui(container: HTMLElement, data: Record<string, any>): void {
  if (!bound) {
    drawError(container, 'data.a2ui: A2UI renderer is not ready');
    return;
  }
  bound(container, data);
}
