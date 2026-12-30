// The app frame around the A2UI surface: product mark, theme toggle, section
// nav and the content slot the surface mounts into.
//
// The shell is built with DOM calls, not innerHTML, and every colour it names
// is a token from theme.ts — so the standalone page and a host iframe draw the
// same chrome, and dark mode needs no second stylesheet.
import {applyTheme, currentTheme, cycleTheme} from './theme';
import type {ThemeMode} from './theme';

export interface ShellOptions {
  /**
   * Inside an MCP Apps frame. The frame is opaque-origin with no base URL, so
   * relative nav links would go nowhere: the nav is left out.
   */
  hosted?: boolean;
}

interface NavItem {
  label: string;
  href: string;
}

// Only two of these are routes (/, /admin); the rest are anchors on the
// overview page, which is why they carry a fragment.
const NAV: readonly NavItem[] = [
  {label: 'Overview', href: '/'},
  {label: 'Cards', href: '/#gallery'},
  {label: 'Instances', href: '/#surface-root'},
  {label: 'Admin', href: '/admin'},
  {label: 'API', href: '/api/genui/apps'},
];

const THEME_LABEL: Record<ThemeMode, string> = {
  system: 'System',
  light: 'Light',
  dark: 'Dark',
};

const STYLE_ID = 'genui-shell-styles';

const SHELL_CSS = `
:root {
  color-scheme: light dark;
}
html,
body {
  margin: 0;
  padding: 0;
}
body {
  min-height: 100vh;
  background: var(--background);
  color: var(--foreground);
  font-family: var(--font-sans);
  font-size: 14px;
  line-height: 1.55;
  -webkit-font-smoothing: antialiased;
}
.genui-shell {
  min-height: 100vh;
  display: flex;
  flex-direction: column;
}
.genui-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 12px 20px;
  background: var(--card);
  color: var(--card-foreground);
  border-bottom: 1px solid var(--border);
}
.genui-brand {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
}
.genui-mark {
  display: grid;
  place-items: center;
  flex: none;
  width: 28px;
  height: 28px;
  border-radius: calc(var(--radius) * 0.7);
  background: var(--primary);
  color: var(--primary-foreground);
  font-family: var(--font-mono);
  font-size: 13px;
  font-weight: 700;
  line-height: 1;
}
.genui-wordmark {
  font-size: 15px;
  font-weight: 600;
  letter-spacing: -0.01em;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.genui-toggle {
  flex: none;
  font: inherit;
  font-size: 12px;
  padding: 6px 12px;
  border: 1px solid var(--border);
  border-radius: calc(var(--radius) * 0.7);
  background: var(--muted);
  color: var(--foreground);
  cursor: pointer;
  transition: background 120ms ease, color 120ms ease;
}
.genui-toggle:hover {
  background: var(--accent);
  color: var(--accent-foreground);
  border-color: var(--ring);
}
.genui-nav {
  display: flex;
  gap: 4px;
  padding: 0 16px;
  background: var(--card);
  border-bottom: 1px solid var(--border);
  overflow-x: auto;
}
.genui-nav a {
  padding: 9px 10px 7px;
  font-size: 13px;
  color: var(--muted-foreground);
  text-decoration: none;
  white-space: nowrap;
  border-bottom: 2px solid transparent;
}
.genui-nav a:hover {
  color: var(--foreground);
}
.genui-nav a[aria-current="page"] {
  color: var(--foreground);
  border-bottom-color: var(--primary);
}
.genui-content {
  flex: 1;
  width: 100%;
  max-width: 940px;
  margin: 0 auto;
  padding: 20px;
  display: flex;
  flex-direction: column;
  gap: 14px;
}
#standalone-toolbar {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
#standalone-toolbar[hidden] {
  display: none;
}
#standalone-toolbar button {
  font: inherit;
  font-size: 13px;
  padding: 6px 12px;
  border: 1px solid var(--border);
  border-radius: calc(var(--radius) * 0.65);
  background: var(--card);
  color: var(--card-foreground);
  box-shadow: var(--shadow-sm);
  cursor: pointer;
}
#standalone-toolbar button:hover {
  background: var(--accent);
  color: var(--accent-foreground);
  border-color: var(--ring);
}
#surface-root {
  display: block;
  scroll-margin-top: 12px;
}
#instance-meta {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 6px;
  max-width: 68ch;
  margin: 0;
  font-size: 12px;
  color: var(--muted-foreground);
}
#instance-meta[hidden] {
  display: none;
}
#instance-meta code {
  font-family: var(--font-mono);
  font-size: 11px;
  padding: 1px 6px;
  border-radius: calc(var(--radius) * 0.4);
  background: var(--muted);
  color: var(--foreground);
}
#status {
  margin: 0;
  font-size: 12px;
  color: var(--muted-foreground);
}
#status.status-error {
  color: var(--destructive);
  font-weight: 600;
}
#status a {
  color: var(--primary);
}
#gallery {
  scroll-margin-top: 12px;
}
:focus-visible {
  outline: 2px solid var(--ring);
  outline-offset: 2px;
}
@media (max-width: 600px) {
  .genui-header {
    padding: 10px 14px;
  }
  .genui-content {
    padding: 14px;
  }
}
/* Gallery: the shell renders the <section>, src/gallery.ts fills it. One page
   stylesheet keeps the modules' markup free of style decisions. */
.genui-gallery {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.genui-gallery-head {
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.genui-gallery-title {
  margin: 0;
  font-size: 12px;
  font-weight: 600;
  letter-spacing: 0.06em;
  text-transform: uppercase;
  color: var(--muted-foreground);
}
.genui-gallery-hint {
  margin: 0;
  font-size: 13px;
  color: var(--muted-foreground);
}
.genui-cards {
  display: grid;
  gap: 12px;
  grid-template-columns: repeat(auto-fill, minmax(220px, 1fr));
}
.genui-card {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 6px;
  padding: 14px;
  background: var(--card);
  color: var(--card-foreground);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  box-shadow: var(--shadow-sm);
}
.genui-card-name {
  margin: 0;
  font-size: 14px;
  font-weight: 600;
}
.genui-card-kind {
  font-family: var(--font-mono);
  font-size: 11px;
  padding: 1px 6px;
  border-radius: calc(var(--radius) * 0.4);
  background: var(--muted);
  color: var(--muted-foreground);
}
.genui-card-copy {
  margin: 0;
  font-size: 12px;
  color: var(--muted-foreground);
}
.genui-card-open {
  margin-top: auto;
  font: inherit;
  font-size: 12px;
  font-weight: 600;
  padding: 6px 12px;
  border: 1px solid transparent;
  border-radius: calc(var(--radius) * 0.6);
  background: var(--primary);
  color: var(--primary-foreground);
  cursor: pointer;
}
.genui-card-open:hover {
  border-color: var(--ring);
}
.genui-card-open:disabled {
  opacity: 0.6;
  cursor: progress;
}
.genui-card-error,
.genui-pending {
  margin: 0;
  font-size: 12px;
}
.genui-card-error {
  color: var(--destructive);
  font-weight: 600;
  white-space: pre-wrap;
}
.genui-pending {
  color: var(--muted-foreground);
}
/* Viewer: the genui/1 envelope and adapters share these theme tokens. */
.genui-viewer-envelope {
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.genui-viewer-title {
  margin: 0;
  font-size: 16px;
  font-weight: 600;
  color: var(--foreground);
}
.genui-viewer-body {
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.genui-viewer-error {
  padding: 10px 12px;
  border: 1px solid var(--destructive);
  border-radius: calc(var(--radius) * 0.7);
  background: var(--card);
  color: var(--destructive);
  font-size: 13px;
  white-space: pre-wrap;
}
.genui-viewer-gallery {
  display: grid;
  gap: 10px;
  grid-template-columns: repeat(auto-fill, minmax(160px, 1fr));
}
.genui-viewer-preview {
  margin: 0;
  color: var(--muted-foreground);
  font-size: 12px;
}
.genui-viewer-facts {
  width: 100%;
  border-collapse: collapse;
  font-size: 13px;
}
.genui-viewer-facts th,
.genui-viewer-facts td {
  padding: 6px 8px;
  border-bottom: 1px solid var(--border);
  text-align: left;
  vertical-align: top;
}
.genui-viewer-facts th {
  color: var(--muted-foreground);
  font-weight: 600;
}
.genui-viewer-facts td {
  color: var(--foreground);
}
.genui-viewer-download {
  align-self: flex-start;
  color: var(--primary);
  font-size: 13px;
  font-weight: 600;
  text-decoration: underline;
}
`;

function injectStyles(): void {
  if (document.getElementById(STYLE_ID)) return;
  const style = document.createElement('style');
  style.id = STYLE_ID;
  style.textContent = SHELL_CSS;
  document.head.append(style);
}

function element<K extends keyof HTMLElementTagNameMap>(
  tag: K,
  className?: string,
): HTMLElementTagNameMap[K] {
  const node = document.createElement(tag);
  if (className) node.className = className;
  return node;
}

/** True when this page is the overview itself, not an anchor or a subpage. */
function onOverview(): boolean {
  return window.location.pathname === '/' && window.location.hash === '';
}

function buildNav(): HTMLElement {
  const nav = element('nav', 'genui-nav');
  nav.setAttribute('aria-label', 'Sections');
  for (const item of NAV) {
    const link = element('a');
    link.href = item.href;
    link.textContent = item.label;
    if (item.href === '/' && onOverview()) {
      link.setAttribute('aria-current', 'page');
    }
    nav.append(link);
  }
  return nav;
}

/**
 * Render the shell into `container`, adopting whatever mount points it
 * already holds (toolbar, surface root, status line) into the content slot.
 *
 * Returns the content slot: the element the card surface mounts into.
 */
export function renderShell(
  container: HTMLElement,
  options: ShellOptions = {},
): HTMLElement {
  injectStyles();
  // Re-run from a host that re-renders the frame: drop the old frame first,
  // keeping the mount points that belong to index.html.
  const previous = container.querySelector(':scope > .genui-shell');
  const mounts = Array.from(
    previous ? previous.querySelectorAll('#standalone-toolbar, #surface-root, #instance-meta, #status')
      : container.children,
  );
  previous?.remove();

  const shell = element('div', 'genui-shell');
  shell.dataset.hosted = options.hosted ? 'true' : 'false';

  const header = element('header', 'genui-header');
  const brand = element('div', 'genui-brand');
  const mark = element('span', 'genui-mark');
  mark.setAttribute('aria-hidden', 'true');
  mark.textContent = 'G';
  const wordmark = element('span', 'genui-wordmark');
  wordmark.textContent = 'GenUI Explorer';
  brand.append(mark, wordmark);

  const toggle = element('button', 'genui-toggle');
  toggle.type = 'button';
  toggle.title = 'Switch between system, light and dark';
  const paintToggle = (mode: ThemeMode): void => {
    toggle.textContent = `Theme: ${THEME_LABEL[mode]}`;
    toggle.setAttribute('aria-label', `Theme: ${THEME_LABEL[mode]}`);
  };
  paintToggle(currentTheme());
  toggle.addEventListener('click', () => {
    // cycleTheme reads the stored choice, so a toggle in another tab is not
    // overwritten by this one's stale idea of the mode.
    paintToggle(applyTheme(cycleTheme()));
  });
  header.append(brand, toggle);
  shell.append(header);

  if (!options.hosted) shell.append(buildNav());

  const content = element('div', 'genui-content');
  content.id = 'shell-content';
  content.append(...mounts);

  if (!options.hosted) {
    // Filled by gallery.ts; the `Cards` nav item anchors here.
    const gallery = element('section', 'genui-gallery');
    gallery.id = 'gallery';
    gallery.setAttribute('aria-label', 'Card gallery');
    content.append(gallery);
  }

  shell.append(content);
  container.append(shell);
  return content;
}
