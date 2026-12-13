// Theme ownership for the single-file UI.
//
// Every colour the page uses comes from tokens.generated.ts, which ship both
// palettes. The tokens are injected here as one <style> element rather than
// linked: the same bundle is served at `/` and rendered inside an MCP App
// iframe, and that frame is an opaque-origin srcdoc document with no base URL
// to fetch `/theme.css` against. It has to carry its own tokens.
import {tokensCSS} from './tokens.generated';

/** The three preferences the toggle cycles through. */
export type ThemeMode = 'light' | 'dark' | 'system';

/** Where the choice is remembered across reloads. */
export const THEME_KEY = 'genui-theme';

// Cycle order: system, light, dark, back to system.
const MODES: readonly ThemeMode[] = ['system', 'light', 'dark'];
const STYLE_ID = 'genui-tokens';

function isMode(value: string | null): value is ThemeMode {
  return value !== null && (MODES as readonly string[]).includes(value);
}

/** Inline the generated stylesheet once, before anything paints. */
function injectTokens(): void {
  if (typeof document === 'undefined') return;
  if (document.getElementById(STYLE_ID)) return;
  const style = document.createElement('style');
  style.id = STYLE_ID;
  style.textContent = tokensCSS;
  document.head.append(style);
}

/**
 * The stored preference, or 'system' when nothing is stored or the store is
 * unreachable — a host sandbox can be opaque-origin, where localStorage
 * throws on read and on write.
 */
export function currentTheme(): ThemeMode {
  try {
    const stored = localStorage.getItem(THEME_KEY);
    return isMode(stored) ? stored : 'system';
  } catch {
    return 'system';
  }
}

/**
 * Apply `mode` to the document and persist it.
 *
 * The generated stylesheet keys its palettes three ways: bare `:root` for
 * light, `.dark` for an explicit dark choice, and a `prefers-color-scheme`
 * block guarded by `:root:not([data-theme="light"])` for the system case. So
 * an explicit choice needs both `data-theme` (which the media block keys off)
 * and the `dark` class (which the explicit block keys off); 'system' removes
 * both and lets the media query decide.
 */
export function applyTheme(mode: ThemeMode): ThemeMode {
  if (typeof document === 'undefined') return mode;
  const root = document.documentElement;
  if (mode === 'system') {
    delete root.dataset.theme;
    root.classList.remove('dark');
  } else {
    root.dataset.theme = mode;
    root.classList.toggle('dark', mode === 'dark');
  }
  // Native controls and scrollbars follow the same choice.
  root.style.colorScheme = mode === 'system' ? 'light dark' : mode;
  try {
    localStorage.setItem(THEME_KEY, mode);
  } catch {
    // Storage unavailable: the choice still applies to this page.
  }
  return mode;
}

/** The mode after this one: system → light → dark → system. */
export function cycleTheme(): ThemeMode {
  const index = MODES.indexOf(currentTheme());
  return MODES[(index + 1) % MODES.length];
}

// Apply the remembered choice at module load, so a reload never flashes the
// wrong palette.
injectTokens();
applyTheme(currentTheme());
