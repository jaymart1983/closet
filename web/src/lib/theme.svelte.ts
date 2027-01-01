import { ACCENT_PRESETS, type AccentPreset } from '@mwap/ui';

export { ACCENT_PRESETS, type AccentPreset };
export type ClosetThemeMode = 'warm-parchment' | 'dark';

function readTheme(): ClosetThemeMode {
	try {
		const scheme = localStorage.getItem('color-scheme');
		if (scheme === 'dark') return 'dark';
		const saved = localStorage.getItem('closet-theme');
		if (saved === 'dark') return 'dark';
	} catch {
		// ignore
	}
	return 'warm-parchment';
}

function readAccent(): AccentPreset {
	try {
		const saved = localStorage.getItem('mwap-accent');
		if (saved && ACCENT_PRESETS.some((p) => p.id === saved)) {
			return saved as AccentPreset;
		}
	} catch {
		// ignore
	}
	return 'teal';
}

function applyTheme(mode: ClosetThemeMode, accent: AccentPreset) {
	if (typeof document === 'undefined') return;
	document.documentElement.dataset.theme = mode;
	document.documentElement.dataset.accent = accent;
	const meta = document.querySelector<HTMLMetaElement>('meta[name="color-scheme"]');
	if (meta) {
		meta.content = mode === 'dark' ? 'dark' : 'light';
	}
}

export function createClosetThemeStore() {
	let mode = $state<ClosetThemeMode>('warm-parchment');
	let accent = $state<AccentPreset>('teal');

	function init(): () => void {
		if (typeof window === 'undefined') return () => {};
		mode = readTheme();
		accent = readAccent();
		applyTheme(mode, accent);

		const onStorage = () => {
			mode = readTheme();
			accent = readAccent();
			applyTheme(mode, accent);
		};
		window.addEventListener('storage', onStorage);
		return () => window.removeEventListener('storage', onStorage);
	}

	function setMode(next: ClosetThemeMode) {
		mode = next;
		try {
			localStorage.setItem('closet-theme', next);
			localStorage.setItem('color-scheme', next === 'dark' ? 'dark' : 'light');
		} catch {
			// ignore
		}
		applyTheme(mode, accent);
	}

	function setAccent(next: AccentPreset) {
		accent = next;
		try {
			localStorage.setItem('mwap-accent', next);
		} catch {
			// ignore
		}
		applyTheme(mode, accent);
	}

	return {
		get mode() {
			return mode;
		},
		get accent() {
			return accent;
		},
		init,
		setMode,
		setAccent
	};
}

export const closetTheme = createClosetThemeStore();
