<script lang="ts">
	import { onMount } from 'svelte';
	import { AiChatComposer } from '@mwap/ui';
	import {
		AI_COMPOSER_MODELS,
		apiFetch,
		weatherEmoji,
		type PackingItem,
		type PackingTrip,
		type WardrobeItem
	} from '$lib/api';

	let items = $state<WardrobeItem[]>([]);
	let trips = $state<PackingTrip[]>([]);
	let activeTrip = $state<PackingTrip | null>(null);
	let showNewForm = $state(false);

	// New trip form fields
	let destination = $state('');
	let startDate = $state('');
	let endDate = $state('');
	let daysCount = $state(4);
	let occasionNotes = $state('');

	// Composer & manual add
	let chatInput = $state('');
	let selectedModel = $state('gemini-2.5-flash');
	let newItemName = $state('');
	let newItemCat = $state('essentials');
	let busy = $state(false);
	let errorMsg = $state('');

	const itemMap = $derived(new Map(items.map((it) => [it.id, it])));

	const packedStats = $derived.by(() => {
		const list = activeTrip?.packing_items ?? [];
		const packed = list.filter((p) => p.packed).length;
		const total = list.length;
		const pct = total > 0 ? Math.round((packed / total) * 100) : 0;
		return { packed, total, pct };
	});

	async function loadAll() {
		try {
			const [itemsRes, tripsRes] = await Promise.all([
				apiFetch<{ items: WardrobeItem[] }>('/api/items'),
				apiFetch<{ trips: PackingTrip[] }>('/api/packing/trips')
			]);
			items = itemsRes.items ?? [];
			trips = tripsRes.trips ?? [];
			if (trips.length > 0) {
				activeTrip = trips[0];
			} else {
				showNewForm = true;
			}
		} catch (e) {
			errorMsg = e instanceof Error ? e.message : 'Failed to load packing trips';
		}
	}

	onMount(loadAll);

	async function createTrip(customPrompt = '') {
		if (busy) return;
		if (!destination.trim() && !customPrompt.trim()) {
			errorMsg = 'Enter a destination or describe your trip below.';
			return;
		}
		busy = true;
		errorMsg = '';
		try {
			const res = await apiFetch<{ trip: PackingTrip }>('/api/packing/trips', {
				method: 'POST',
				body: JSON.stringify({
					destination: destination.trim(),
					start_date: startDate,
					end_date: endDate,
					days_count: Number(daysCount) || 4,
					occasion_notes: occasionNotes.trim(),
					prompt: customPrompt,
					model: selectedModel
				})
			});
			trips = [res.trip, ...trips];
			activeTrip = res.trip;
			showNewForm = false;
			destination = '';
			occasionNotes = '';
			chatInput = '';
		} catch (e) {
			errorMsg = e instanceof Error ? e.message : 'Could not generate packing list';
		} finally {
			busy = false;
		}
	}

	async function handleComposerSubmit(text: string, model: string) {
		selectedModel = model;
		chatInput = '';
		if (!activeTrip || showNewForm) {
			await createTrip(text);
			return;
		}
		busy = true;
		errorMsg = '';
		try {
			const res = await apiFetch<{ trip: PackingTrip }>(`/api/packing/trips/${activeTrip.id}/chat`, {
				method: 'POST',
				body: JSON.stringify({ message: text, model })
			});
			activeTrip = res.trip;
			trips = trips.map((t) => (t.id === res.trip.id ? res.trip : t));
		} catch (e) {
			chatInput = text;
			errorMsg = e instanceof Error ? e.message : 'Could not update packing plan';
		} finally {
			busy = false;
		}
	}

	async function savePackingItems(nextItems: PackingItem[]) {
		if (!activeTrip) return;
		activeTrip = { ...activeTrip, packing_items: nextItems };
		try {
			const res = await apiFetch<{ trip: PackingTrip }>(`/api/packing/trips/${activeTrip.id}`, {
				method: 'PATCH',
				body: JSON.stringify({ packing_items: nextItems })
			});
			activeTrip = res.trip;
			trips = trips.map((t) => (t.id === res.trip.id ? res.trip : t));
		} catch (e) {
			errorMsg = e instanceof Error ? e.message : 'Could not save packing update';
		}
	}

	function togglePacked(id: string) {
		if (!activeTrip) return;
		const next = activeTrip.packing_items.map((p) => (p.id === id ? { ...p, packed: !p.packed } : p));
		savePackingItems(next);
	}

	function removePackingItem(id: string) {
		if (!activeTrip) return;
		savePackingItems(activeTrip.packing_items.filter((p) => p.id !== id));
	}

	function addManualItem(e: Event) {
		e.preventDefault();
		if (!activeTrip || !newItemName.trim()) return;
		const next: PackingItem[] = [
			...activeTrip.packing_items,
			{
				id: `manual-${Date.now()}`,
				name: newItemName.trim(),
				category: newItemCat,
				quantity: 1,
				packed: false
			}
		];
		newItemName = '';
		savePackingItems(next);
	}

	async function deleteTrip(id: string) {
		if (!confirm('Delete this packing trip?')) return;
		await apiFetch(`/api/packing/trips/${id}`, { method: 'DELETE' });
		trips = trips.filter((t) => t.id !== id);
		if (activeTrip?.id === id) {
			activeTrip = trips[0] ?? null;
			if (!activeTrip) showNewForm = true;
		}
	}
</script>

<div class="packing-shell">
	<div class="page-header" style="margin-bottom:.75rem;">
		<div>
			<h1 class="page-title">Smart Packing Lists</h1>
			<p class="page-subtitle">
				Capsule packing plans matched to destination weather, your real closet, and your
				<a href="/space" style="color:var(--accent); font-weight:600;">Travel Essentials</a> tile.
			</p>
		</div>
		<button
			type="button"
			class="btn btn-primary btn-sm"
			onclick={() => (showNewForm = !showNewForm)}
		>
			{showNewForm && activeTrip ? 'Back to Trip' : '+ Plan New Trip'}
		</button>
	</div>

	{#if trips.length > 0}
		<div class="chip-bar" style="margin-bottom:.85rem;">
			{#each trips as t (t.id)}
				<button
					type="button"
					class="chip"
					class:active={!showNewForm && activeTrip?.id === t.id}
					onclick={() => {
						activeTrip = t;
						showNewForm = false;
					}}
				>
					🧳 {t.title}
				</button>
			{/each}
		</div>
	{/if}

	{#if errorMsg}<div class="error-banner" style="margin-bottom:.85rem;">{errorMsg}</div>{/if}

	{#if showNewForm || !activeTrip}
		<form
			class="card trip-form"
			onsubmit={(e) => {
				e.preventDefault();
				createTrip();
			}}
		>
			<h2 style="margin:0 0 .25rem; font-size:1.12rem;">Where are you headed?</h2>
			<p class="muted" style="margin:0 0 .85rem; font-size:.88rem;">
				Fill out the quick details below — or just tell your AI packer in the chat bar at the bottom!
			</p>

			<div class="form-grid">
				<div>
					<label class="label" for="pk-dest">Destination</label>
					<input
						id="pk-dest"
						class="input"
						bind:value={destination}
						placeholder="e.g. Savannah, GA or Paris"
						required
					/>
				</div>
				<div>
					<label class="label" for="pk-days">How long (days)</label>
					<input id="pk-days" class="input" type="number" min="1" max="30" bind:value={daysCount} />
				</div>
				<div>
					<label class="label" for="pk-start">Start Date (optional)</label>
					<input id="pk-start" class="input" type="date" bind:value={startDate} />
				</div>
				<div>
					<label class="label" for="pk-end">End Date (optional)</label>
					<input id="pk-end" class="input" type="date" bind:value={endDate} />
				</div>
			</div>

			<div style="margin-top:.7rem;">
				<label class="label" for="pk-occ">What are you packing for?</label>
				<textarea
					id="pk-occ"
					class="textarea"
					rows="2"
					bind:value={occasionNotes}
					placeholder="e.g. Long weekend getaway: lots of walking, one nice birthday dinner, casual coffee shops, carry-on only"
				></textarea>
			</div>

			<div class="row" style="margin-top:.85rem;">
				<button type="submit" class="btn btn-primary" disabled={busy}>
					{busy ? '✨ Building capsule & checking forecast...' : '✨ Build Smart Packing List'}
				</button>
			</div>
		</form>
	{:else}
		<div class="trip-content">
			<!-- Header & Progress -->
			<div class="card">
				<div class="row" style="margin-bottom:.5rem;">
					<div>
						<h2 style="margin:0; font-size:1.2rem;">{activeTrip.title}</h2>
						<p class="muted" style="margin:.15rem 0 0; font-size:.86rem;">
							{activeTrip.destination || 'Trip'} · {activeTrip.days_count} {activeTrip.days_count === 1 ? 'day' : 'days'}
							{#if activeTrip.start_date}· {activeTrip.start_date}{activeTrip.end_date ? ` → ${activeTrip.end_date}` : ''}{/if}
						</p>
					</div>
					<div class="spacer"></div>
					<button
						type="button"
						class="btn btn-sm btn-danger"
						onclick={() => activeTrip && deleteTrip(activeTrip.id)}
					>
						Delete Trip
					</button>
				</div>

				<div class="progress-wrap">
					<div class="row" style="margin-bottom:.35rem; font-size:.86rem;">
						<strong>Packing Progress</strong>
						<div class="spacer"></div>
						<span><strong>{packedStats.packed} / {packedStats.total}</strong> packed ({packedStats.pct}%)</span>
					</div>
					<div class="progress-track">
						<div class="progress-fill" style="width:{packedStats.pct}%"></div>
					</div>
				</div>

				{#if activeTrip.weather_forecast}
					<div class="weather-strip">
						<div class="row" style="margin-bottom:.4rem;">
							<strong style="font-size:.86rem;">
								{weatherEmoji(activeTrip.weather_forecast.icon)} Destination Weather
							</strong>
							<span class="muted" style="font-size:.82rem;">{activeTrip.weather_forecast.summary}</span>
						</div>
						{#if activeTrip.weather_forecast.seasonal_note}
							<p class="muted" style="margin:0; font-size:.84rem;">
								{activeTrip.weather_forecast.seasonal_note}
							</p>
						{:else if activeTrip.weather_forecast.days?.length}
							<div class="forecast-days">
								{#each activeTrip.weather_forecast.days.slice(0, 7) as d (d.date)}
									<div class="day-pill">
										<span class="day-date">{d.date.slice(5)}</span>
										<span class="day-icon">{weatherEmoji(d.icon)}</span>
										<span class="day-temp">{d.temp_high}° / {d.temp_low}°</span>
										{#if d.precip_prob >= 20}
											<span class="day-rain">{d.precip_prob}% 💧</span>
										{/if}
									</div>
								{/each}
							</div>
						{/if}
					</div>
				{/if}
			</div>

			<div class="trip-grid">
				<!-- Interactive Checklist -->
				<section class="card">
					<h3 style="margin:0 0 .65rem; font-size:1.02rem;">Packing Checklist</h3>

					<div class="checklist">
						{#each activeTrip.packing_items as pi (pi.id)}
							{@const piece = pi.wardrobe_item_id ? itemMap.get(pi.wardrobe_item_id) : undefined}
							<div class="pack-row" class:packed={pi.packed}>
								<input
									type="checkbox"
									checked={pi.packed}
									onchange={() => togglePacked(pi.id)}
									aria-label={`Mark ${pi.name} packed`}
								/>
								{#if piece?.active_image_url}
									<div class="studio-frame mini-thumb">
										<img src={piece.active_image_url} alt={piece.title} loading="lazy" />
									</div>
								{/if}
								<div class="pack-info">
									<div class="pack-name">
										{pi.name}
										{#if pi.quantity > 1}<span class="pill">×{pi.quantity}</span>{/if}
									</div>
									<div class="muted" style="font-size:.76rem;">
										<span style="text-transform:capitalize;">{pi.category}</span>
										{#if pi.notes}· {pi.notes}{/if}
									</div>
								</div>
								<button
									type="button"
									class="del-x"
									aria-label="Remove item"
									onclick={() => removePackingItem(pi.id)}
								>
									×
								</button>
							</div>
						{/each}
					</div>

					<form class="add-inline" onsubmit={addManualItem}>
						<input
							class="input"
							bind:value={newItemName}
							placeholder="Add item (e.g. Sunglasses, Travel steamer)..."
						/>
						<select class="select" style="max-width:130px;" bind:value={newItemCat}>
							<option value="essentials">Essentials</option>
							<option value="toiletries">Toiletries</option>
							<option value="tech">Tech</option>
							<option value="top">Top</option>
							<option value="bottom">Bottom</option>
							<option value="shoes">Shoes</option>
							<option value="accessory">Accessory</option>
						</select>
						<button type="submit" class="btn btn-sm">+ Add</button>
					</form>
				</section>

				<!-- Day-by-Day Outfit Schedule -->
				<section class="card">
					<h3 style="margin:0 0 .65rem; font-size:1.02rem;">Day-by-Day Outfit Schedule</h3>
					{#if activeTrip.day_plans.length === 0}
						<p class="muted" style="margin:0; font-size:.88rem;">No daily outfit breakdown yet.</p>
					{:else}
						<div class="day-plans">
							{#each activeTrip.day_plans as dp (dp.day)}
								<div class="day-card">
									<div class="row" style="margin-bottom:.35rem;">
										<strong>{dp.label || `Day ${dp.day}`}</strong>
										<div class="spacer"></div>
										{#if dp.weather}<span class="pill">{dp.weather}</span>{/if}
									</div>
									{#if dp.outfit_item_ids?.length}
										<div class="day-thumbs">
											{#each dp.outfit_item_ids as wid (wid)}
												{@const piece = itemMap.get(wid)}
												{#if piece}
													<div class="day-piece" title={piece.title}>
														<div class="studio-frame day-piece-img">
															<img src={piece.active_image_url} alt={piece.title} loading="lazy" />
														</div>
														<span>{piece.title}</span>
													</div>
												{/if}
											{/each}
										</div>
									{/if}
									{#if dp.notes}
										<p class="muted" style="margin:.4rem 0 0; font-size:.83rem;">{dp.notes}</p>
									{/if}
								</div>
							{/each}
						</div>
					{/if}

					{#if activeTrip.chat_history.length > 0}
						<div class="trip-notes-feed">
							<strong style="font-size:.84rem;">Stylist Notes &amp; Refinements</strong>
							{#each activeTrip.chat_history.slice(-4) as msg, i (i)}
								<div class="mini-msg" class:user={msg.role === 'user'}>
									{msg.content}
								</div>
							{/each}
						</div>
					{/if}
				</section>
			</div>
		</div>
	{/if}

	<div class="composer-dock">
		<AiChatComposer
			bind:value={chatInput}
			bind:selectedModel={selectedModel}
			models={AI_COMPOSER_MODELS}
			loading={busy}
			placeholder={activeTrip && !showNewForm
				? 'Refine this list... (e.g. Add one rain jacket and swap heels for comfy flats)'
				: 'Or describe your trip directly: 5 days in Seattle for a conference & sightseeing...'}
			onPlusClick={() => (showNewForm = true)}
			onSend={({ text, model }) => handleComposerSubmit(text, model)}
		/>
	</div>
</div>

<style>
	.packing-shell {
		display: flex;
		flex-direction: column;
		min-height: calc(100dvh - 115px);
		gap: 0.25rem;
	}
	.trip-form {
		padding: 1.2rem;
		margin-bottom: 1rem;
	}
	.form-grid {
		display: grid;
		grid-template-columns: 1fr;
		gap: 0.7rem;
	}
	@media (min-width: 640px) {
		.form-grid {
			grid-template-columns: 1fr 1fr;
		}
	}
	.trip-content {
		display: flex;
		flex-direction: column;
		gap: 0.9rem;
		flex: 1;
		padding-bottom: 1.2rem;
	}
	.progress-wrap {
		margin-top: 0.65rem;
	}
	.progress-track {
		height: 10px;
		border-radius: var(--r-pill);
		background: var(--surface-subtle);
		overflow: hidden;
	}
	.progress-fill {
		height: 100%;
		background: var(--accent);
		border-radius: var(--r-pill);
		transition: width 220ms var(--ease-out);
	}
	.weather-strip {
		margin-top: 0.9rem;
		padding-top: 0.8rem;
		border-top: 1px solid var(--border-subtle);
	}
	.forecast-days {
		display: flex;
		gap: 0.5rem;
		overflow-x: auto;
		padding-bottom: 0.2rem;
	}
	.day-pill {
		flex-shrink: 0;
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 0.15rem;
		padding: 0.45rem 0.65rem;
		border-radius: var(--r-md);
		background: var(--surface-subtle);
		border: 1px solid var(--border-subtle);
		font-size: 0.76rem;
	}
	.day-date {
		font-weight: 700;
	}
	.day-icon {
		font-size: 1.1rem;
	}
	.day-rain {
		color: var(--info);
		font-weight: 600;
	}
	.trip-grid {
		display: grid;
		grid-template-columns: 1fr;
		gap: 0.9rem;
	}
	@media (min-width: 860px) {
		.trip-grid {
			grid-template-columns: 1.15fr 1fr;
			align-items: start;
		}
	}
	.checklist {
		display: flex;
		flex-direction: column;
		gap: 0.45rem;
	}
	.pack-row {
		display: flex;
		align-items: center;
		gap: 0.6rem;
		padding: 0.48rem 0.55rem;
		border-radius: var(--r-md);
		border: 1px solid var(--border-subtle);
		background: var(--surface-raised);
	}
	.pack-row.packed {
		opacity: 0.62;
	}
	.pack-row.packed .pack-name {
		text-decoration: line-through;
	}
	.pack-row input[type='checkbox'] {
		width: 19px;
		height: 19px;
		accent-color: var(--accent);
		flex-shrink: 0;
	}
	.mini-thumb {
		width: 40px;
		height: 46px;
		border-radius: 6px;
		border: 1px solid var(--border-subtle);
		padding: 2px;
		flex-shrink: 0;
	}
	.mini-thumb img {
		width: 100%;
		height: 100%;
		object-fit: contain;
	}
	.pack-info {
		flex: 1;
		min-width: 0;
	}
	.pack-name {
		font-weight: 600;
		font-size: 0.9rem;
		display: flex;
		align-items: center;
		gap: 0.35rem;
	}
	.del-x {
		border: none;
		background: transparent;
		color: var(--text-muted);
		font-size: 1.1rem;
		cursor: pointer;
		padding: 0.2rem 0.4rem;
	}
	.add-inline {
		display: flex;
		gap: 0.45rem;
		margin-top: 0.75rem;
		flex-wrap: wrap;
	}
	.add-inline .input {
		flex: 1 1 160px;
	}
	.day-plans {
		display: flex;
		flex-direction: column;
		gap: 0.7rem;
	}
	.day-card {
		padding: 0.75rem;
		border-radius: var(--r-md);
		background: var(--surface-subtle);
		border: 1px solid var(--border-subtle);
	}
	.day-thumbs {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(74px, 1fr));
		gap: 0.45rem;
		margin-top: 0.45rem;
	}
	.day-piece {
		display: flex;
		flex-direction: column;
		gap: 0.2rem;
		font-size: 0.72rem;
	}
	.day-piece span {
		white-space: nowrap;
		overflow: hidden;
		text-overflow: ellipsis;
	}
	.day-piece-img {
		aspect-ratio: 4 / 5;
		border-radius: 6px;
		border: 1px solid var(--border-subtle);
		padding: 3px;
	}
	.day-piece-img img {
		width: 100%;
		height: 100%;
		object-fit: contain;
	}
	.trip-notes-feed {
		margin-top: 0.9rem;
		padding-top: 0.8rem;
		border-top: 1px solid var(--border-subtle);
		display: flex;
		flex-direction: column;
		gap: 0.4rem;
	}
	.mini-msg {
		font-size: 0.83rem;
		padding: 0.5rem 0.7rem;
		border-radius: 10px;
		background: var(--surface-subtle);
		line-height: 1.4;
	}
	.mini-msg.user {
		background: var(--accent-soft);
		color: var(--accent);
		align-self: flex-end;
	}
	.composer-dock {
		position: sticky;
		bottom: calc(0.6rem + var(--safe-bottom));
		z-index: 15;
		padding-top: 0.4rem;
	}
</style>
