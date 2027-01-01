<script lang="ts">
	import { onDestroy } from 'svelte';
	import { AI_MODELS } from '$lib/api';

	interface Props {
		value?: string;
		model?: string;
		placeholder?: string;
		busy?: boolean;
		showAttach?: boolean;
		attachLabel?: string;
		onSubmit: (text: string, model: string) => void | Promise<void>;
		onAttachClick?: () => void;
	}

	let {
		value = $bindable(''),
		model = $bindable('gemini-2.5-flash'),
		placeholder = 'Ask anything about outfits, weather, or styling...',
		busy = false,
		showAttach = true,
		attachLabel = 'Add photo or quick action',
		onSubmit,
		onAttachClick
	}: Props = $props();

	let textareaEl = $state<HTMLTextAreaElement | null>(null);
	let modelMenuOpen = $state(false);
	let listening = $state(false);
	let voiceSupported = $state(
		typeof window !== 'undefined' &&
			('SpeechRecognition' in window || 'webkitSpeechRecognition' in window)
	);
	let recognition: {
		stop: () => void;
		start: () => void;
		lang: string;
		interimResults: boolean;
		continuous: boolean;
		onresult: ((ev: { results: ArrayLike<ArrayLike<{ transcript: string }>> }) => void) | null;
		onend: (() => void) | null;
		onerror: (() => void) | null;
	} | null = null;

	const selectedModel = $derived(AI_MODELS.find((m) => m.id === model) ?? AI_MODELS[0]);
	const canSend = $derived(!busy && value.trim().length > 0);

	function autoResize() {
		if (!textareaEl) return;
		textareaEl.style.height = 'auto';
		textareaEl.style.height = Math.min(textareaEl.scrollHeight, 168) + 'px';
	}

	async function submit() {
		const trimmed = value.trim();
		if (!trimmed || busy) return;
		modelMenuOpen = false;
		await onSubmit(trimmed, model);
		if (textareaEl) {
			textareaEl.style.height = 'auto';
		}
	}

	function handleKeydown(e: KeyboardEvent) {
		if (e.key === 'Enter' && !e.shiftKey) {
			e.preventDefault();
			submit();
		}
	}

	function toggleVoice() {
		if (!voiceSupported) return;
		if (listening && recognition) {
			recognition.stop();
			listening = false;
			return;
		}
		const ctor =
			(window as unknown as Record<string, unknown>).SpeechRecognition ||
			(window as unknown as Record<string, unknown>).webkitSpeechRecognition;
		if (typeof ctor !== 'function') return;

		try {
			const rec = new (ctor as new () => typeof recognition)();
			if (!rec) return;
			rec.lang = 'en-US';
			rec.interimResults = false;
			rec.continuous = false;
			rec.onresult = (ev) => {
				const parts: string[] = [];
				for (let i = 0; i < ev.results.length; i++) {
					const alt = ev.results[i]?.[0];
					if (alt?.transcript) parts.push(alt.transcript.trim());
				}
				const spoken = parts.join(' ').trim();
				if (spoken) {
					value = value.trim() ? `${value.trim()} ${spoken}` : spoken;
					requestAnimationFrame(autoResize);
				}
			};
			rec.onend = () => {
				listening = false;
			};
			rec.onerror = () => {
				listening = false;
			};
			recognition = rec;
			listening = true;
			rec.start();
		} catch {
			listening = false;
		}
	}

	onDestroy(() => {
		if (recognition && listening) {
			try {
				recognition.stop();
			} catch {
				// ignore
			}
		}
	});
</script>

<div class="composer-bezel">
	<div class="composer-card">
		<textarea
			bind:this={textareaEl}
			bind:value
			class="composer-input"
			rows="1"
			{placeholder}
			disabled={busy}
			oninput={autoResize}
			onkeydown={handleKeydown}
			aria-label={placeholder}
		></textarea>

		<div class="composer-toolbar">
			<div class="toolbar-left">
				{#if showAttach}
					<button
						type="button"
						class="icon-btn"
						title={attachLabel}
						aria-label={attachLabel}
						onclick={() => onAttachClick?.()}
					>
						<svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round">
							<path d="M12 5v14M5 12h14" />
						</svg>
					</button>
				{/if}

				<div class="model-picker">
					<button
						type="button"
						class="model-trigger"
						aria-haspopup="listbox"
						aria-expanded={modelMenuOpen}
						onclick={() => (modelMenuOpen = !modelMenuOpen)}
					>
						<svg class="gemini-sparkle" width="16" height="16" viewBox="0 0 24 24" aria-hidden="true">
							<defs>
								<linearGradient id="gemGrad" x1="2" y1="2" x2="22" y2="22" gradientUnits="userSpaceOnUse">
									<stop offset="0%" stop-color="#ea4335" />
									<stop offset="35%" stop-color="#fbbc04" />
									<stop offset="68%" stop-color="#34a853" />
									<stop offset="100%" stop-color="#4285f4" />
								</linearGradient>
							</defs>
							<path
								d="M12 2 C12.8 7.5 16.5 11.2 22 12 C16.5 12.8 12.8 16.5 12 22 C11.2 16.5 7.5 12.8 2 12 C7.5 11.2 11.2 7.5 12 2 Z"
								fill="url(#gemGrad)"
							/>
						</svg>
						<span class="model-name">{selectedModel.label}</span>
						<span class="model-sub">{selectedModel.sub}</span>
						<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
							<path d="m6 9 6 6 6-6" />
						</svg>
					</button>

					{#if modelMenuOpen}
						<div class="model-menu" role="listbox">
							{#each AI_MODELS as opt (opt.id)}
								<button
									type="button"
									role="option"
									aria-selected={opt.id === model}
									class="model-option"
									class:selected={opt.id === model}
									onclick={() => {
										model = opt.id;
										modelMenuOpen = false;
									}}
								>
									<span>{opt.label} <strong>{opt.sub}</strong></span>
									{#if opt.id === model}
										<span class="check">✓</span>
									{/if}
								</button>
							{/each}
						</div>
					{/if}
				</div>
			</div>

			<div class="toolbar-right">
				<button
					type="button"
					class="icon-btn mic-btn"
					class:listening
					disabled={!voiceSupported || busy}
					title={voiceSupported ? (listening ? 'Stop voice input' : 'Speak prompt') : 'Voice input unsupported in this browser'}
					aria-label="Voice dictation"
					onclick={toggleVoice}
				>
					<svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round">
						<path d="M12 2a3 3 0 0 0-3 3v7a3 3 0 0 0 6 0V5a3 3 0 0 0-3-3Z" />
						<path d="M19 10v2a7 7 0 0 1-14 0v-2" />
						<line x1="12" x2="12" y1="19" y2="22" />
					</svg>
				</button>

				<button
					type="button"
					class="send-btn"
					class:ready={canSend}
					disabled={!canSend}
					aria-label="Send message"
					onclick={submit}
				>
					{#if busy}
						<span class="spinner" aria-hidden="true"></span>
					{:else}
						<svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.1" stroke-linecap="round" stroke-linejoin="round">
							<path d="M5 12h14" />
							<path d="m12 5 7 7-7 7" />
						</svg>
					{/if}
				</button>
			</div>
		</div>
	</div>
</div>

<style>
	.composer-bezel {
		width: 100%;
		padding: 5px;
		border-radius: 30px;
		background: var(--composer-bezel);
		border: 1px solid var(--composer-ring);
		box-shadow: var(--shadow-md);
		transition: border-color var(--dur-fast) var(--ease-out);
	}

	.composer-bezel:focus-within {
		border-color: color-mix(in oklab, var(--accent) 48%, var(--composer-ring));
	}

	.composer-card {
		background: var(--surface-raised);
		border: 1px solid var(--border-subtle);
		border-radius: 25px;
		padding: 0.9rem 1.05rem 0.65rem;
		display: flex;
		flex-direction: column;
		gap: 0.55rem;
	}

	.composer-input {
		width: 100%;
		border: none;
		outline: none;
		resize: none;
		background: transparent;
		color: var(--text);
		font-size: 1rem;
		line-height: 1.45;
		padding: 0.1rem 0.25rem;
		max-height: 168px;
		overflow-y: auto;
	}

	.composer-input::placeholder {
		color: var(--text-muted);
		opacity: 0.82;
	}

	.composer-toolbar {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 0.5rem;
	}

	.toolbar-left,
	.toolbar-right {
		display: flex;
		align-items: center;
		gap: 0.35rem;
	}

	.icon-btn {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		width: 36px;
		height: 36px;
		border-radius: 999px;
		border: none;
		background: transparent;
		color: var(--text);
		cursor: pointer;
		transition: background var(--dur-fast) var(--ease-out), color var(--dur-fast) var(--ease-out);
	}

	.icon-btn:hover:not(:disabled) {
		background: var(--hover);
	}

	.icon-btn:disabled {
		opacity: 0.38;
		cursor: not-allowed;
	}

	.mic-btn.listening {
		background: var(--danger-bg);
		color: var(--danger);
		animation: pulse 1.2s ease-in-out infinite;
	}

	@keyframes pulse {
		0%, 100% { transform: scale(1); }
		50% { transform: scale(1.08); }
	}

	.model-picker {
		position: relative;
	}

	.model-trigger {
		display: inline-flex;
		align-items: center;
		gap: 0.42rem;
		padding: 0.36rem 0.65rem;
		border-radius: 999px;
		border: none;
		background: transparent;
		color: var(--text);
		font-size: 0.88rem;
		cursor: pointer;
		transition: background var(--dur-fast) var(--ease-out);
	}

	.model-trigger:hover {
		background: var(--hover);
	}

	.model-name {
		font-weight: 600;
	}

	.model-sub {
		color: var(--text-muted);
		font-weight: 500;
	}

	.model-menu {
		position: absolute;
		bottom: calc(100% + 8px);
		left: 0;
		min-width: 190px;
		background: var(--surface-raised);
		border: 1px solid var(--border);
		border-radius: 14px;
		box-shadow: var(--shadow-md);
		padding: 0.35rem;
		z-index: 40;
		display: flex;
		flex-direction: column;
		gap: 2px;
	}

	.model-option {
		display: flex;
		align-items: center;
		justify-content: space-between;
		padding: 0.5rem 0.7rem;
		border: none;
		border-radius: 10px;
		background: transparent;
		color: var(--text);
		font-size: 0.86rem;
		text-align: left;
		cursor: pointer;
	}

	.model-option:hover,
	.model-option.selected {
		background: var(--accent-soft);
		color: var(--accent);
	}

	.send-btn {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		width: 38px;
		height: 38px;
		border-radius: 999px;
		border: none;
		background: var(--surface-subtle);
		color: var(--text-muted);
		cursor: pointer;
		transition: all var(--dur-fast) var(--ease-out);
	}

	.send-btn.ready {
		background: var(--accent);
		color: var(--accent-ink);
	}

	.send-btn.ready:hover:not(:disabled) {
		filter: brightness(1.08);
	}

	.send-btn:disabled {
		cursor: default;
	}

	.spinner {
		width: 16px;
		height: 16px;
		border-radius: 999px;
		border: 2px solid currentColor;
		border-top-color: transparent;
		animation: spin 0.75s linear infinite;
	}

	@keyframes spin {
		to { transform: rotate(360deg); }
	}
</style>
