<script lang="ts">
	import { onMount } from 'svelte';
	import {
		apiFetch,
		GARMENT_SLOTS,
		type GarmentSlot,
		type Outfit,
		type StylistPreferences,
		type WardrobeItem
	} from '$lib/api';
	import ItemDetailModal from '$lib/components/ItemDetailModal.svelte';

	let items = $state<WardrobeItem[]>([]);
	let outfits = $state<Outfit[]>([]);
	let prefs = $state<StylistPreferences | null>(null);
	let loading = $state(true);
	let errorMsg = $state('');

	let activeTab = $state<'wardrobe' | 'outfits'>('wardrobe');
	let selectedSlot = $state<'all' | GarmentSlot>('all');
	let search = $state('');
	let favoritesOnly = $state(false);
	let hideLaundry = $state(false);
	let activeItem = $state<WardrobeItem | null>(null);

	async function loadAll() {
		loading = true;
		errorMsg = '';
		try {
			const [itemsRes, outfitsRes, prefsRes] = await Promise.all([
				apiFetch<{ items: WardrobeItem[] }>('/api/items'),
				apiFetch<{ outfits: Outfit[] }>('/api/outfits'),
				apiFetch<{ preferences: StylistPreferences }>('/api/preferences')
			]);
			items = itemsRes.items ?? [];
			outfits = outfitsRes.outfits ?? [];
			prefs = prefsRes.preferences;
		} catch (e) {
			errorMsg = e instanceof Error ? e.message : 'Could not load wardrobe';
		} finally {
			loading = false;
		}
	}

	onMount(loadAll);

	const itemMap = $derived(new Map(items.map((it) => [it.id, it])));

	const filteredItems = $derived(
		items.filter((it) => {
			if (selectedSlot !== 'all' && it.garment_slot !== selectedSlot) return false;
			if (favoritesOnly && !it.favorite) return false;
			if (hideLaundry && it.in_laundry) return false;
			const q = search.trim().toLowerCase();
			if (q) {
				const hay = [
					it.title,
					it.category,
					it.garment_slot,
					it.subcategory,
					it.pattern,
					it.notes,
					...(it.colors || []),
					...(it.tags || [])
				]
					.join(' ')
					.toLowerCase();
				if (!hay.includes(q)) return false;
			}
			return true;
		})
	);

	function handleItemUpdated(updated: WardrobeItem) {
		items = items.map((it) => (it.id === updated.id ? updated : it));
		if (activeItem?.id === updated.id) {
			activeItem = updated;
		}
	}

	function handleItemDeleted(id: string) {
		items = items.filter((it) => it.id !== id);
		if (activeItem?.id === id) activeItem = null;
	}

	async function toggleFavorite(e: Event, it: WardrobeItem) {
		e.stopPropagation();
		try {
			const res = await apiFetch<{ item: WardrobeItem }>(`/api/items/${it.id}`, {
				method: 'PATCH',
				body: JSON.stringify({ favorite: !it.favorite })
			});
			handleItemUpdated(res.item);
		} catch {
			// ignore transient error
		}
	}

	async function deleteOutfit(id: string) {
		if (!confirm('Delete this saved outfit?')) return;
		await apiFetch(`/api/outfits/${id}`, { method: 'DELETE' });
		outfits = outfits.filter((o) => o.id !== id);
	}

	async function logOutfitWorn(o: Outfit) {
		const res = await apiFetch<{ outfit: Outfit }>(`/api/outfits/${o.id}`, {
			method: 'PATCH',
			body: JSON.stringify({ wear_today: true })
		});
		outfits = outfits.map((x) => (x.id === o.id ? res.outfit : x));
	}
</script>

<div class="page-header">
	<div>
		<h1 class="page-title">My Closet</h1>
		<p class="page-subtitle">
			{items.length} {items.length === 1 ? 'piece' : 'pieces'} · {outfits.length} saved {outfits.length === 1 ? 'outfit' : 'outfits'}
		</p>
	</div>

	<div class="row">
		<div class="segmented">
			<button
				type="button"
				class="seg-btn"
				class:active={activeTab === 'wardrobe'}
				onclick={() => (activeTab = 'wardrobe')}
			>
				Wardrobe ({items.length})
			</button>
			<button
				type="button"
				class="seg-btn"
				class:active={activeTab === 'outfits'}
				onclick={() => (activeTab = 'outfits')}
			>
				Saved Outfits ({outfits.length})
			</button>
		</div>
	</div>
</div>

{#if errorMsg}
	<div class="error-banner" style="margin-bottom:1rem;">{errorMsg}</div>
{/if}

{#if activeTab === 'wardrobe'}
	<div class="toolbar-stack">
		<div class="row">
			<input
				class="input search-input"
				type="search"
				bind:value={search}
				placeholder="Search by color, fabric, style, or title..."
			/>
			<button
				type="button"
				class="chip"
				class:active={favoritesOnly}
				onclick={() => (favoritesOnly = !favoritesOnly)}
			>
				♥ Favorites
			</button>
			{#if prefs?.enable_laundry_tracking}
				<button
					type="button"
					class="chip"
					class:active={hideLaundry}
					onclick={() => (hideLaundry = !hideLaundry)}
				>
					Clean Only
				</button>
			{/if}
		</div>

		<div class="chip-bar" role="tablist" aria-label="Garment slots">
			{#each GARMENT_SLOTS as slot (slot.id)}
				<button
					type="button"
					class="chip"
					class:active={selectedSlot === slot.id}
					onclick={() => (selectedSlot = slot.id)}
				>
					{slot.label}
				</button>
			{/each}
		</div>
	</div>

	{#if loading}
		<div class="card" style="text-align:center; padding:2.5rem;">
			<p class="muted" style="margin:0;">Arranging your wardrobe...</p>
		</div>
	{:else if items.length === 0}
		<div class="card empty-hero">
			<img src="/logo.svg" alt="" width="64" height="64" />
			<h2>Welcome to your digital closet</h2>
			<p class="muted">
				Link your Google Photos album in <strong>Personal Space</strong> for automatic AI syncing,
				or snap/upload pieces right away. Every garment gets an instant studio cutout and AI tags ready for Virtual Try-On!
			</p>
			<div class="row" style="justify-content:center; margin-top:.5rem;">
				<a class="btn btn-primary" href="/space">Open Personal Space</a>
				<a class="btn" href="/import">+ Add Pieces Now</a>
				<a class="btn btn-soft" href="/routines">AI Sync Routines</a>
			</div>
		</div>
	{:else if filteredItems.length === 0}
		<div class="card" style="text-align:center; padding:2rem;">
			<p class="muted" style="margin:0 0 .65rem;">No pieces match your current filters.</p>
			<button
				type="button"
				class="btn btn-sm"
				onclick={() => {
					selectedSlot = 'all';
					search = '';
					favoritesOnly = false;
					hideLaundry = false;
				}}
			>
				Clear Filters
			</button>
		</div>
	{:else}
		<div class="wardrobe-grid">
			{#each filteredItems as it (it.id)}
				<article
					class="garment-card"
					onclick={() => (activeItem = it)}
					onkeydown={(e) => e.key === 'Enter' && (activeItem = it)}
					role="button"
					tabindex="0"
				>
					<div class="studio-frame garment-photo">
						{#if it.active_image_url}
							<img src={it.active_image_url} alt={it.title} loading="lazy" />
						{/if}
						<button
							type="button"
							class="fav-dot"
							class:fav={it.favorite}
							aria-label="Toggle favorite"
							onclick={(e) => toggleFavorite(e, it)}
						>
							{it.favorite ? '♥' : '♡'}
						</button>
						{#if it.active_image_variant === 'polished'}
							<span class="polish-badge">✨ Studio</span>
						{/if}
						{#if prefs?.enable_laundry_tracking && it.in_laundry}
							<span class="laundry-badge">🧺 Laundry</span>
						{/if}
					</div>
					<div class="garment-meta">
						<div class="garment-meta-top">
							<div style="min-width:0; flex:1;">
								<h3 class="garment-title">{it.title}</h3>
								<div class="garment-sub">
									<span>{it.garment_slot || it.category}</span>
									{#if it.colors?.length}
										<span>· {it.colors[0]}</span>
									{/if}
								</div>
							</div>
							<a
								class="tryon-mini"
								href={`/try-on?item_id=${encodeURIComponent(it.id)}`}
								onclick={(e) => e.stopPropagation()}
								title="Try this piece on in Fitting Room"
							>
								Try On
							</a>
						</div>
					</div>
				</article>
			{/each}
		</div>
	{/if}
{:else}
	{#if outfits.length === 0}
		<div class="card empty-hero">
			<h2>No saved outfits yet</h2>
			<p class="muted">
				Chat with your AI Stylist to build weather-ready outfits from your wardrobe and save your favorites here.
			</p>
			<a class="btn btn-primary" href="/stylist">Open AI Stylist →</a>
		</div>
	{:else}
		<div class="outfits-grid">
			{#each outfits as o (o.id)}
				<article class="card outfit-card">
					<div class="row" style="margin-bottom:.5rem;">
						<div>
							<h3 style="margin:0; font-size:1.02rem;">{o.name}</h3>
							{#if o.occasion}
								<span class="muted" style="font-size:.82rem;">{o.occasion}</span>
							{/if}
						</div>
						<div class="spacer"></div>
						{#if o.worn_dates?.length}
							<span class="pill">Worn {o.worn_dates.length}×</span>
						{/if}
					</div>

					<div class="outfit-strip">
						{#each o.item_ids as itemId (itemId)}
							{@const piece = itemMap.get(itemId)}
							{#if piece}
								<button
									type="button"
									class="outfit-thumb studio-frame"
									title={piece.title}
									onclick={() => (activeItem = piece)}
								>
									<img src={piece.active_image_url} alt={piece.title} loading="lazy" />
								</button>
							{/if}
						{/each}
					</div>

					{#if o.notes}
						<p class="muted" style="margin:.6rem 0 0; font-size:.86rem;">{o.notes}</p>
					{/if}

					<div class="row" style="margin-top:.75rem;">
						{#if prefs?.enable_laundry_tracking}
							<button type="button" class="btn btn-soft btn-sm" onclick={() => logOutfitWorn(o)}>
								Wearing Today
							</button>
						{/if}
						<div class="spacer"></div>
						<button type="button" class="btn btn-sm btn-danger" onclick={() => deleteOutfit(o.id)}>
							Delete
						</button>
					</div>
				</article>
			{/each}
		</div>
	{/if}
{/if}

<ItemDetailModal
	item={activeItem}
	enableLaundryTracking={Boolean(prefs?.enable_laundry_tracking)}
	onClose={() => (activeItem = null)}
	onUpdated={handleItemUpdated}
	onDeleted={handleItemDeleted}
/>

<style>
	.segmented {
		display: inline-flex;
		padding: 3px;
		background: var(--surface-subtle);
		border: 1px solid var(--border-subtle);
		border-radius: var(--r-pill);
	}
	.seg-btn {
		border: none;
		background: transparent;
		color: var(--text-muted);
		padding: 0.36rem 0.85rem;
		border-radius: var(--r-pill);
		font-size: 0.84rem;
		font-weight: 600;
		cursor: pointer;
	}
	.seg-btn.active {
		background: var(--surface-raised);
		color: var(--text);
		box-shadow: var(--shadow-sm);
	}
	.toolbar-stack {
		display: flex;
		flex-direction: column;
		gap: 0.65rem;
		margin-bottom: 1rem;
	}
	.search-input {
		flex: 1 1 220px;
	}
	.empty-hero {
		text-align: center;
		padding: 2.5rem 1.5rem;
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 0.55rem;
	}
	.empty-hero h2 {
		margin: 0.25rem 0 0;
		font-size: 1.2rem;
	}
	.empty-hero p {
		margin: 0;
		max-width: 480px;
		line-height: 1.5;
	}
	.wardrobe-grid {
		display: grid;
		grid-template-columns: repeat(2, minmax(0, 1fr));
		gap: 0.8rem;
	}
	@media (min-width: 640px) {
		.wardrobe-grid {
			grid-template-columns: repeat(3, minmax(0, 1fr));
		}
	}
	@media (min-width: 980px) {
		.wardrobe-grid {
			grid-template-columns: repeat(4, minmax(0, 1fr));
		}
	}
	.garment-card {
		background: var(--surface);
		border: 1px solid var(--border-subtle);
		border-radius: var(--r-lg);
		overflow: hidden;
		cursor: pointer;
		box-shadow: var(--shadow-sm);
		transition: transform var(--dur-fast) var(--ease-out), box-shadow var(--dur-fast) var(--ease-out);
	}
	.garment-card:hover {
		transform: translateY(-2px);
		box-shadow: var(--shadow-md);
	}
	.garment-photo {
		aspect-ratio: 4 / 5;
		padding: 0.65rem;
	}
	.garment-photo img {
		width: 100%;
		height: 100%;
		object-fit: contain;
	}
	.fav-dot {
		position: absolute;
		top: 8px;
		right: 8px;
		width: 32px;
		height: 32px;
		border-radius: 999px;
		border: 1px solid var(--border-subtle);
		background: rgba(253, 251, 247, 0.88);
		color: var(--text-muted);
		font-size: 0.95rem;
		cursor: pointer;
		display: grid;
		place-items: center;
	}
	.fav-dot.fav {
		color: #be123c;
	}
	.polish-badge {
		position: absolute;
		bottom: 8px;
		left: 8px;
		font-size: 0.7rem;
		font-weight: 700;
		padding: 0.16rem 0.48rem;
		border-radius: var(--r-pill);
		background: rgba(15, 118, 110, 0.9);
		color: #fff;
	}
	.laundry-badge {
		position: absolute;
		top: 8px;
		left: 8px;
		font-size: 0.7rem;
		font-weight: 700;
		padding: 0.16rem 0.48rem;
		border-radius: var(--r-pill);
		background: var(--warn-bg);
		color: var(--warn);
	}
	.garment-meta {
		padding: 0.6rem 0.7rem 0.7rem;
		border-top: 1px solid var(--border-subtle);
	}
	.garment-meta-top {
		display: flex;
		align-items: center;
		gap: 0.45rem;
	}
	.tryon-mini {
		flex-shrink: 0;
		font-size: 0.72rem;
		font-weight: 700;
		padding: 0.22rem 0.5rem;
		border-radius: var(--r-pill);
		background: var(--accent-soft);
		color: var(--accent);
		text-decoration: none;
		border: 1px solid color-mix(in oklab, var(--accent) 26%, transparent);
	}
	.tryon-mini:hover {
		background: var(--accent);
		color: var(--accent-ink);
	}
	.garment-title {
		margin: 0;
		font-size: 0.9rem;
		line-height: 1.25;
		white-space: nowrap;
		overflow: hidden;
		text-overflow: ellipsis;
	}
	.garment-sub {
		margin-top: 0.2rem;
		font-size: 0.78rem;
		color: var(--text-muted);
		text-transform: capitalize;
	}
	.outfits-grid {
		display: grid;
		grid-template-columns: 1fr;
		gap: 0.9rem;
	}
	@media (min-width: 720px) {
		.outfits-grid {
			grid-template-columns: repeat(2, minmax(0, 1fr));
		}
	}
	.outfit-strip {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(76px, 1fr));
		gap: 0.45rem;
	}
	.outfit-thumb {
		aspect-ratio: 4 / 5;
		border-radius: var(--r-md);
		border: 1px solid var(--border-subtle);
		padding: 0.3rem;
		cursor: pointer;
	}
	.outfit-thumb img {
		width: 100%;
		height: 100%;
		object-fit: contain;
	}
</style>
