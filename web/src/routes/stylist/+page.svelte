<script lang="ts">
	import { onMount } from 'svelte';
	import { AiChatComposer } from '@mwap/ui';
	import {
		AI_COMPOSER_MODELS,
		apiFetch,
		weatherEmoji,
		type Outfit,
		type StylistMessage,
		type StylistPreferences,
		type StylistThread,
		type SuggestedOutfit,
		type WardrobeItem,
		type WeatherSnapshot
	} from '$lib/api';
	import ItemDetailModal from '$lib/components/ItemDetailModal.svelte';

	let items = $state<WardrobeItem[]>([]);
	let prefs = $state<StylistPreferences | null>(null);
	let weather = $state<WeatherSnapshot | null>(null);
	let threads = $state<StylistThread[]>([]);
	let activeThread = $state<StylistThread | null>(null);
	let messages = $state<StylistMessage[]>([]);

	let promptText = $state('');
	let selectedModel = $state('gemini-2.5-flash');
	let locationOverride = $state('');
	let busy = $state(false);
	let showConsiderations = $state(false);
	let errorMsg = $state('');
	let toastMsg = $state('');

	let inspectItem = $state<WardrobeItem | null>(null);
	let swapTarget = $state<{ msgId: string; outfitIdx: number; itemIdx: number; category: string } | null>(null);
	let savedOutfitKeys = $state<Record<string, boolean>>({});

	const itemMap = $derived(new Map(items.map((it) => [it.id, it])));

	const QUICK_PROMPTS = [
		'What should I wear today based on the weather?',
		'Smart-casual outfit for lunch and lots of walking',
		'Cozy layered look for chilly indoor AC and sunny afternoon',
		'Elevated dinner outfit using one of my favorite pieces'
	];

	async function loadInit() {
		try {
			const [itemsRes, prefsRes, threadsRes] = await Promise.all([
				apiFetch<{ items: WardrobeItem[] }>('/api/items'),
				apiFetch<{ preferences: StylistPreferences }>('/api/preferences'),
				apiFetch<{ threads: StylistThread[] }>('/api/stylist/threads')
			]);
			items = itemsRes.items ?? [];
			prefs = prefsRes.preferences;
			threads = threadsRes.threads ?? [];

			if (threads.length > 0) {
				await openThread(threads[0].id);
			}
			// Non-blocking weather fetch
			apiFetch<{ weather: WeatherSnapshot | null }>('/api/weather')
				.then((r) => {
					weather = r.weather;
				})
				.catch(() => {});
		} catch (e) {
			errorMsg = e instanceof Error ? e.message : 'Failed to load stylist';
		}
	}

	onMount(loadInit);

	async function openThread(id: string) {
		try {
			const res = await apiFetch<{ thread: StylistThread; messages: StylistMessage[] }>(
				`/api/stylist/threads/${id}`
			);
			activeThread = res.thread;
			messages = res.messages ?? [];
		} catch (e) {
			errorMsg = e instanceof Error ? e.message : 'Could not open thread';
		}
	}

	function startNewChat() {
		activeThread = null;
		messages = [];
		errorMsg = '';
	}

	async function deleteThread(id: string) {
		await apiFetch(`/api/stylist/threads/${id}`, { method: 'DELETE' });
		threads = threads.filter((t) => t.id !== id);
		if (activeThread?.id === id) {
			if (threads.length > 0) await openThread(threads[0].id);
			else startNewChat();
		}
	}

	async function toggleConsideration(id: string) {
		if (!prefs) return;
		const next: StylistPreferences = {
			...prefs,
			considerations: prefs.considerations.map((c) =>
				c.id === id ? { ...c, enabled: !c.enabled } : c
			)
		};
		prefs = next;
		try {
			const res = await apiFetch<{ preferences: StylistPreferences }>('/api/preferences', {
				method: 'PUT',
				body: JSON.stringify(next)
			});
			prefs = res.preferences;
		} catch {
			// ignore transient save error
		}
	}

	async function handleSend(text: string, model: string) {
		if (busy) return;
		busy = true;
		errorMsg = '';
		promptText = '';

		const optimisticUser: StylistMessage = {
			id: `tmp-${Date.now()}`,
			thread_id: activeThread?.id ?? '',
			role: 'user',
			content: text,
			suggested_outfits: [],
			model: '',
			created_at: new Date().toISOString()
		};
		messages = [...messages, optimisticUser];

		try {
			const res = await apiFetch<{
				thread: StylistThread;
				user_message: StylistMessage;
				assistant_message: StylistMessage;
			}>('/api/stylist/chat', {
				method: 'POST',
				body: JSON.stringify({
					thread_id: activeThread?.id ?? '',
					message: text,
					model,
					location: locationOverride.trim()
				})
			});
			activeThread = res.thread;
			if (!threads.some((t) => t.id === res.thread.id)) {
				threads = [res.thread, ...threads];
			}
			messages = [
				...messages.filter((m) => m.id !== optimisticUser.id),
				res.user_message,
				res.assistant_message
			];
			if (res.assistant_message?.weather_snapshot) {
				weather = res.assistant_message.weather_snapshot;
			}
		} catch (e) {
			messages = messages.filter((m) => m.id !== optimisticUser.id);
			promptText = text;
			errorMsg = e instanceof Error ? e.message : 'Stylist request failed';
		} finally {
			busy = false;
		}
	}

	async function saveSuggestedOutfit(msgId: string, idx: number, outfit: SuggestedOutfit, ws?: WeatherSnapshot | null) {
		const key = `${msgId}-${idx}`;
		try {
			await apiFetch<{ outfit: Outfit }>('/api/outfits', {
				method: 'POST',
				body: JSON.stringify({
					name: outfit.name,
					occasion: outfit.weather_fit || '',
					notes: [outfit.reasoning, outfit.styling_tip].filter(Boolean).join(' · '),
					item_ids: outfit.item_ids,
					weather_context: ws ?? weather
				})
			});
			savedOutfitKeys = { ...savedOutfitKeys, [key]: true };
			toastMsg = `Saved "${outfit.name}" to your Outfits!`;
			setTimeout(() => (toastMsg = ''), 3200);
		} catch (e) {
			errorMsg = e instanceof Error ? e.message : 'Could not save outfit';
		}
	}

	async function markOutfitWornToday(outfit: SuggestedOutfit) {
		try {
			await Promise.all(
				outfit.item_ids.map((id) =>
					apiFetch(`/api/items/${id}`, {
						method: 'PATCH',
						body: JSON.stringify({ log_worn_now: true })
					})
				)
			);
			toastMsg = `Logged "${outfit.name}" as worn today!`;
			setTimeout(() => (toastMsg = ''), 3200);
		} catch (e) {
			errorMsg = e instanceof Error ? e.message : 'Could not log wear';
		}
	}

	function applySwap(replacementId: string) {
		if (!swapTarget) return;
		const { msgId, outfitIdx, itemIdx } = swapTarget;
		messages = messages.map((m) => {
			if (m.id !== msgId) return m;
			const nextOutfits = m.suggested_outfits.map((o, oi) => {
				if (oi !== outfitIdx) return o;
				const nextIds = [...o.item_ids];
				nextIds[itemIdx] = replacementId;
				return { ...o, item_ids: nextIds };
			});
			return { ...m, suggested_outfits: nextOutfits };
		});
		swapTarget = null;
	}

	const swapCandidates = $derived(
		swapTarget
			? items.filter((it) => !swapTarget?.category || it.category === swapTarget.category)
			: []
	);
</script>

<div class="stylist-shell">
	<div class="page-header" style="margin-bottom:.75rem;">
		<div>
			<h1 class="page-title">AI Stylist</h1>
			<div class="row" style="margin-top:.3rem;">
				{#if weather}
					<span class="pill pill-accent">
						{weatherEmoji(weather.icon)} {weather.summary}
					</span>
				{:else}
					<a class="pill" href="/settings#stylist" style="text-decoration:none;">
						🌤️ Set Home Location for Live Weather
					</a>
				{/if}
				<button
					type="button"
					class="pill"
					style="cursor:pointer;"
					onclick={() => (showConsiderations = !showConsiderations)}
				>
					⚙ Considerations ({prefs?.considerations.filter((c) => c.enabled).length ?? 0})
				</button>
				<a class="pill" href="/space" style="text-decoration:none;">✨ Linked: My Style Tile</a>
			</div>
		</div>

		<div class="row">
			<button type="button" class="btn btn-sm" onclick={startNewChat}>+ New Chat</button>
		</div>
	</div>

	{#if showConsiderations && prefs}
		<div class="card considerations-drawer">
			<div class="row" style="margin-bottom:.5rem;">
				<strong style="font-size:.9rem;">Standing Considerations</strong>
				<div class="spacer"></div>
				<input
					class="input"
					style="max-width:220px; padding:.35rem .65rem; font-size:.84rem;"
					bind:value={locationOverride}
					placeholder="Override city for this chat..."
				/>
			</div>
			<div class="row">
				{#each prefs.considerations as c (c.id)}
					<button
						type="button"
						class="chip"
						class:active={c.enabled}
						title={c.description}
						onclick={() => toggleConsideration(c.id)}
					>
						{c.enabled ? '✓ ' : ''}{c.label}
					</button>
				{/each}
			</div>
		</div>
	{/if}

	{#if threads.length > 0}
		<div class="chip-bar" style="margin-bottom:.75rem;">
			{#each threads as t (t.id)}
				<div class="thread-chip" class:active={activeThread?.id === t.id}>
					<button type="button" class="thread-btn" onclick={() => openThread(t.id)}>
						{t.title}
					</button>
					<button
						type="button"
						class="thread-del"
						aria-label="Delete thread"
						onclick={() => deleteThread(t.id)}
					>
						×
					</button>
				</div>
			{/each}
		</div>
	{/if}

	{#if errorMsg}<div class="error-banner" style="margin-bottom:.75rem;">{errorMsg}</div>{/if}
	{#if toastMsg}<div class="ok-banner" style="margin-bottom:.75rem;">{toastMsg}</div>{/if}

	<div class="chat-feed">
		{#if messages.length === 0}
			<div class="card welcome-card">
				<h2 style="margin:0 0 .35rem; font-size:1.15rem;">What are we dressing for?</h2>
				<p class="muted" style="margin:0 0 .85rem; font-size:.92rem;">
					I'll style outfits directly from your {items.length} wardrobe {items.length === 1 ? 'piece' : 'pieces'}, tailored to live weather and your standing considerations.
				</p>
				<div class="prompt-grid">
					{#each QUICK_PROMPTS as q (q)}
						<button type="button" class="prompt-card" onclick={() => handleSend(q, selectedModel)}>
							{q}
						</button>
					{/each}
				</div>
			</div>
		{:else}
			{#each messages as m (m.id)}
				<div class="msg-row" class:user={m.role === 'user'}>
					<div class="msg-bubble" class:user={m.role === 'user'}>
						<p class="msg-text">{m.content}</p>
						{#if m.role === 'assistant' && m.weather_snapshot?.summary}
							<div class="muted" style="font-size:.76rem; margin-top:.35rem;">
								{weatherEmoji(m.weather_snapshot.icon)} {m.weather_snapshot.summary}
							</div>
						{/if}
					</div>

					{#if m.role === 'assistant' && m.suggested_outfits?.length > 0}
						<div class="outfits-stack">
							{#each m.suggested_outfits as outfit, oi (oi)}
								{@const savedKey = `${m.id}-${oi}`}
								<article class="card outfit-suggestion">
									<div class="row" style="margin-bottom:.45rem;">
										<h3 style="margin:0; font-size:1.02rem;">{outfit.name}</h3>
										<div class="spacer"></div>
										{#if outfit.weather_fit}
											<span class="pill pill-accent">{outfit.weather_fit}</span>
										{/if}
									</div>

									<div class="outfit-pieces-row">
										{#each outfit.item_ids as id, ii (`${id}-${ii}`)}
											{@const piece = itemMap.get(id)}
											{#if piece}
												<div class="piece-tile">
													<button
														type="button"
														class="studio-frame piece-img-btn"
														onclick={() => (inspectItem = piece)}
													>
														<img src={piece.active_image_url} alt={piece.title} loading="lazy" />
													</button>
													<div class="piece-caption">
														<span class="piece-name">{piece.title}</span>
														<button
															type="button"
															class="swap-link"
															onclick={() =>
																(swapTarget = {
																	msgId: m.id,
																	outfitIdx: oi,
																	itemIdx: ii,
																	category: piece.category
																})}
														>
															Swap
														</button>
													</div>
												</div>
											{/if}
										{/each}
									</div>

									{#if outfit.reasoning}
										<p class="outfit-reason">{outfit.reasoning}</p>
									{/if}
									{#if outfit.styling_tip}
										<p class="outfit-tip">✨ <strong>Styling tip:</strong> {outfit.styling_tip}</p>
									{/if}

									<div class="row" style="margin-top:.65rem;">
										<button
											type="button"
											class="btn btn-primary btn-sm"
											disabled={Boolean(savedOutfitKeys[savedKey])}
											onclick={() => saveSuggestedOutfit(m.id, oi, outfit, m.weather_snapshot)}
										>
											{savedOutfitKeys[savedKey] ? '✓ Saved Outfit' : 'Save Outfit'}
										</button>
										{#if outfit.item_ids.length > 0}
											<a
												class="btn btn-soft btn-sm"
												href={`/try-on?item_ids=${encodeURIComponent(outfit.item_ids.join(','))}`}
											>
												👗 Try On Look
											</a>
										{/if}
										{#if prefs?.enable_laundry_tracking}
											<button
												type="button"
												class="btn btn-soft btn-sm"
												onclick={() => markOutfitWornToday(outfit)}
											>
												Wearing Today
											</button>
										{/if}
									</div>
								</article>
							{/each}
						</div>
					{/if}
				</div>
			{/each}

			{#if busy}
				<div class="msg-row">
					<div class="msg-bubble thinking">Putting looks together from your closet...</div>
				</div>
			{/if}
		{/if}
	</div>

	<div class="composer-dock">
		<AiChatComposer
			bind:value={promptText}
			bind:selectedModel={selectedModel}
			models={AI_COMPOSER_MODELS}
			loading={busy}
			placeholder="Ask your stylist... (e.g. Casual coffee & museum walk today)"
			onPlusClick={() => (showConsiderations = !showConsiderations)}
			onSend={({ text, model }) => handleSend(text, model)}
		/>
	</div>
</div>

{#if swapTarget}
	<div class="swap-backdrop" role="dialog" aria-modal="true">
		<div class="card swap-modal">
			<div class="row" style="margin-bottom:.75rem;">
				<h3 style="margin:0; font-size:1rem;">Swap Piece ({swapTarget.category})</h3>
				<div class="spacer"></div>
				<button type="button" class="btn btn-sm" onclick={() => (swapTarget = null)}>Close</button>
			</div>
			<div class="swap-grid">
				{#each swapCandidates as cand (cand.id)}
					<button type="button" class="swap-card" onclick={() => applySwap(cand.id)}>
						<div class="studio-frame swap-img">
							<img src={cand.active_image_url} alt={cand.title} />
						</div>
						<span>{cand.title}</span>
					</button>
				{/each}
			</div>
		</div>
	</div>
{/if}

<ItemDetailModal
	item={inspectItem}
	enableLaundryTracking={Boolean(prefs?.enable_laundry_tracking)}
	onClose={() => (inspectItem = null)}
	onUpdated={(u) => (items = items.map((x) => (x.id === u.id ? u : x)))}
	onDeleted={(id) => (items = items.filter((x) => x.id !== id))}
/>

<style>
	.stylist-shell {
		display: flex;
		flex-direction: column;
		min-height: calc(100dvh - 115px);
	}
	.considerations-drawer {
		margin-bottom: 0.75rem;
		padding: 0.85rem;
	}
	.thread-chip {
		display: inline-flex;
		align-items: center;
		border-radius: var(--r-pill);
		border: 1px solid var(--border-subtle);
		background: var(--surface);
		overflow: hidden;
		flex-shrink: 0;
	}
	.thread-chip.active {
		border-color: var(--accent);
		background: var(--accent-soft);
	}
	.thread-btn {
		border: none;
		background: transparent;
		padding: 0.34rem 0.65rem;
		font-size: 0.82rem;
		font-weight: 600;
		cursor: pointer;
		max-width: 190px;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.thread-del {
		border: none;
		background: transparent;
		padding: 0.34rem 0.5rem 0.34rem 0.1rem;
		cursor: pointer;
		color: var(--text-muted);
	}
	.chat-feed {
		flex: 1;
		display: flex;
		flex-direction: column;
		gap: 0.9rem;
		padding-bottom: 1.25rem;
	}
	.welcome-card {
		padding: 1.35rem;
	}
	.prompt-grid {
		display: grid;
		grid-template-columns: 1fr;
		gap: 0.55rem;
	}
	@media (min-width: 640px) {
		.prompt-grid {
			grid-template-columns: 1fr 1fr;
		}
	}
	.prompt-card {
		text-align: left;
		padding: 0.75rem 0.9rem;
		border-radius: var(--r-md);
		border: 1px solid var(--border-subtle);
		background: var(--surface-subtle);
		color: var(--text);
		font-size: 0.88rem;
		cursor: pointer;
	}
	.prompt-card:hover {
		background: var(--hover);
	}
	.msg-row {
		display: flex;
		flex-direction: column;
		align-items: flex-start;
		gap: 0.65rem;
	}
	.msg-row.user {
		align-items: flex-end;
	}
	.msg-bubble {
		max-width: min(760px, 100%);
		background: var(--surface);
		border: 1px solid var(--border-subtle);
		border-radius: 18px;
		padding: 0.8rem 1rem;
		box-shadow: var(--shadow-sm);
	}
	.msg-bubble.user {
		background: var(--accent);
		color: var(--accent-ink);
		border-color: transparent;
	}
	.msg-bubble.thinking {
		font-style: italic;
		color: var(--text-muted);
	}
	.msg-text {
		margin: 0;
		white-space: pre-wrap;
		line-height: 1.5;
	}
	.outfits-stack {
		width: 100%;
		display: grid;
		grid-template-columns: 1fr;
		gap: 0.8rem;
	}
	.outfit-suggestion {
		padding: 1rem;
	}
	.outfit-pieces-row {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(112px, 1fr));
		gap: 0.6rem;
		margin: 0.6rem 0;
	}
	.piece-tile {
		display: flex;
		flex-direction: column;
		gap: 0.3rem;
	}
	.piece-img-btn {
		aspect-ratio: 4 / 5;
		border-radius: var(--r-md);
		border: 1px solid var(--border-subtle);
		padding: 0.4rem;
		cursor: pointer;
	}
	.piece-img-btn img {
		width: 100%;
		height: 100%;
		object-fit: contain;
	}
	.piece-caption {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 0.25rem;
		font-size: 0.76rem;
	}
	.piece-name {
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
		font-weight: 600;
	}
	.swap-link {
		border: none;
		background: transparent;
		color: var(--accent);
		font-size: 0.75rem;
		font-weight: 700;
		cursor: pointer;
		padding: 0;
	}
	.outfit-reason {
		margin: 0.35rem 0 0;
		font-size: 0.9rem;
		line-height: 1.45;
	}
	.outfit-tip {
		margin: 0.45rem 0 0;
		font-size: 0.85rem;
		color: var(--text-muted);
	}
	.composer-dock {
		position: sticky;
		bottom: calc(0.6rem + var(--safe-bottom));
		z-index: 15;
		padding-top: 0.4rem;
	}
	.swap-backdrop {
		position: fixed;
		inset: 0;
		background: rgba(15, 23, 42, 0.5);
		backdrop-filter: blur(2px);
		display: grid;
		place-items: center;
		padding: 1rem;
		z-index: 220;
	}
	.swap-modal {
		width: min(640px, 100%);
		max-height: 80dvh;
		overflow-y: auto;
	}
	.swap-grid {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(110px, 1fr));
		gap: 0.65rem;
	}
	.swap-card {
		border: 1px solid var(--border-subtle);
		border-radius: var(--r-md);
		background: var(--surface-raised);
		padding: 0.4rem;
		cursor: pointer;
		display: flex;
		flex-direction: column;
		gap: 0.3rem;
		font-size: 0.78rem;
		text-align: left;
	}
	.swap-img {
		aspect-ratio: 4 / 5;
		border-radius: 6px;
		padding: 0.25rem;
	}
	.swap-img img {
		width: 100%;
		height: 100%;
		object-fit: contain;
	}
</style>
