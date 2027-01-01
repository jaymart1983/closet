<script lang="ts">
	import { onMount } from 'svelte';
	import { AiChatComposer } from '@mwap/ui';
	import {
		AI_COMPOSER_MODELS,
		apiFetch,
		GARMENT_SLOTS,
		type ExploreMode,
		type ExploreRecommendation,
		type ExploreStyleProfile,
		type GarmentSlot,
		type SpaceTile
	} from '$lib/api';

	let tiles = $state<SpaceTile[]>([]);
	let selectedTileIds = $state<Set<string>>(new Set());
	let mode = $state<ExploreMode>('match_style');
	let slotFilter = $state<'all' | GarmentSlot>('all');
	let budget = $state('');
	let promptText = $state('');
	let selectedModel = $state('gemini-2.5-flash');

	let styleProfile = $state<ExploreStyleProfile | null>(null);
	let recommendations = $state<ExploreRecommendation[]>([]);
	let viewTab = $state<'all' | 'wishlist'>('all');

	let loading = $state(true);
	let discovering = $state(false);
	let errorMsg = $state('');

	const QUICK_REQUESTS = [
		'Elevated fall tops & lightweight knits under $90',
		'Versatile weekend dresses that work with sneakers or boots',
		'Tailored outerwear & jackets to layer over my basics',
		'Fresh new silhouette ideas to refresh my everyday look'
	];

	async function loadInit() {
		loading = true;
		errorMsg = '';
		try {
			const [tilesRes, recsRes] = await Promise.all([
				apiFetch<{ tiles: SpaceTile[] }>('/api/space/tiles'),
				apiFetch<{ recommendations: ExploreRecommendation[] }>('/api/explore/recommendations')
			]);
			tiles = tilesRes.tiles ?? [];
			recommendations = recsRes.recommendations ?? [];

			// Pre-link My Style and Closet Clothes tiles by default
			const defaults = new Set<string>();
			for (const t of tiles) {
				if (t.slug === 'my-style' || t.slug === 'closet-clothes') {
					defaults.add(t.id);
				}
			}
			if (defaults.size === 0 && tiles.length > 0) {
				defaults.add(tiles[0].id);
			}
			selectedTileIds = defaults;
		} catch (e) {
			errorMsg = e instanceof Error ? e.message : 'Failed to load Style Explore';
		} finally {
			loading = false;
		}
	}

	onMount(loadInit);

	function toggleTile(id: string) {
		const next = new Set(selectedTileIds);
		if (next.has(id)) next.delete(id);
		else next.add(id);
		selectedTileIds = next;
	}

	async function discover(customPrompt?: string, model?: string) {
		if (discovering) return;
		const reqPrompt = (customPrompt ?? promptText).trim();
		const reqModel = model || selectedModel;

		discovering = true;
		errorMsg = '';
		try {
			const res = await apiFetch<{
				style_profile: ExploreStyleProfile;
				recommendations: ExploreRecommendation[];
			}>('/api/explore/discover', {
				method: 'POST',
				body: JSON.stringify({
					linked_tile_ids: Array.from(selectedTileIds),
					mode,
					prompt: reqPrompt,
					garment_slot: slotFilter === 'all' ? '' : slotFilter,
					budget: budget.trim(),
					model: reqModel
				})
			});
			styleProfile = res.style_profile;
			recommendations = [...(res.recommendations ?? []), ...recommendations];
			viewTab = 'all';
		} catch (e) {
			errorMsg = e instanceof Error ? e.message : 'Discovery failed';
		} finally {
			discovering = false;
		}
	}

	async function toggleWishlist(rec: ExploreRecommendation) {
		try {
			const res = await apiFetch<{ recommendation: ExploreRecommendation }>(
				`/api/explore/recommendations/${rec.id}`,
				{
					method: 'PATCH',
					body: JSON.stringify({ saved_wishlist: !rec.saved_wishlist })
				}
			);
			recommendations = recommendations.map((r) => (r.id === res.recommendation.id ? res.recommendation : r));
		} catch {
			// ignore
		}
	}

	async function deleteRec(id: string) {
		await apiFetch(`/api/explore/recommendations/${id}`, { method: 'DELETE' });
		recommendations = recommendations.filter((r) => r.id !== id);
	}

	const displayedRecs = $derived(
		recommendations.filter((r) => {
			if (viewTab === 'wishlist' && !r.saved_wishlist) return false;
			if (slotFilter !== 'all' && r.garment_slot !== slotFilter) return false;
			return true;
		})
	);

	const wishlistCount = $derived(recommendations.filter((r) => r.saved_wishlist).length);
</script>

<div class="explore-shell">
	<div class="page-header" style="margin-bottom:.75rem;">
		<div>
			<h1 class="page-title">Explore &amp; Shop</h1>
			<p class="page-subtitle">
				AI personal shopper grounded in live web search &amp; your Personal Space tiles — every discovery is ready for 1-click Virtual Try-On!
			</p>
		</div>
		<div class="row">
			<div class="segmented">
				<button
					type="button"
					class="seg-btn"
					class:active={viewTab === 'all'}
					onclick={() => (viewTab = 'all')}
				>
					Discoveries ({recommendations.length})
				</button>
				<button
					type="button"
					class="seg-btn"
					class:active={viewTab === 'wishlist'}
					onclick={() => (viewTab = 'wishlist')}
				>
					♥ Wishlist ({wishlistCount})
				</button>
			</div>
		</div>
	</div>

	<!-- Tile Linker + Mode & Budget Controls -->
	<section class="card controls-card">
		<div class="row" style="margin-bottom:.6rem;">
			<strong style="font-size:.86rem;">Link tiles from Personal Space:</strong>
			{#each tiles as t (t.id)}
				{@const linked = selectedTileIds.has(t.id)}
				<button
					type="button"
					class="chip"
					class:active={linked}
					onclick={() => toggleTile(t.id)}
				>
					{linked ? '✓ ' : ''}{t.icon} {t.title}
				</button>
			{/each}
			{#if tiles.length === 0 && !loading}
				<a class="pill" href="/space">+ Add tiles in Personal Space</a>
			{/if}
		</div>

		<div class="mode-row">
			<div class="mode-toggle">
				<button
					type="button"
					class:active={mode === 'match_style'}
					onclick={() => (mode = 'match_style')}
				>
					✨ Match My Style
				</button>
				<button
					type="button"
					class:active={mode === 'expand_style'}
					onclick={() => (mode = 'expand_style')}
				>
					🎨 Fashionable New Ideas
				</button>
			</div>

			<select class="select" style="max-width:155px;" bind:value={slotFilter}>
				{#each GARMENT_SLOTS as sl (sl.id)}
					<option value={sl.id}>{sl.id === 'all' ? 'Any Garment' : sl.label}</option>
				{/each}
			</select>

			<input
				class="input"
				style="max-width:170px;"
				bind:value={budget}
				placeholder="Budget (e.g. under $100)"
			/>

			<button
				type="button"
				class="btn btn-primary btn-sm"
				disabled={discovering}
				onclick={() => discover()}
			>
				{discovering ? '✨ Scouting real styles...' : '✨ Curate Picks Now'}
			</button>
		</div>
	</section>

	{#if errorMsg}<div class="error-banner" style="margin-top:.75rem;">{errorMsg}</div>{/if}

	<!-- AI Style Profile Summary Card -->
	{#if styleProfile}
		<section class="card profile-card" style="margin-top:.85rem;">
			<div class="row" style="margin-bottom:.35rem;">
				<span class="pill pill-accent">✨ Your AI Style Profile</span>
				<h2 style="margin:0; font-size:1.1rem;">{styleProfile.headline}</h2>
			</div>
			<p style="margin:0 0 .55rem; font-size:.92rem; line-height:1.48;">{styleProfile.summary}</p>
			{#if styleProfile.mode_note}
				<p class="muted" style="margin:0 0 .6rem; font-size:.84rem;">{styleProfile.mode_note}</p>
			{/if}
			<div class="row">
				{#each styleProfile.signature_vibes ?? [] as v (v)}
					<span class="pill">{v}</span>
				{/each}
				{#each styleProfile.color_palette ?? [] as col (col)}
					<span class="pill pill-ok">{col}</span>
				{/each}
			</div>
		</section>
	{/if}

	<!-- Discoveries Grid -->
	<div class="explore-feed">
		{#if discovering}
			<div class="card" style="text-align:center; padding:2.2rem;">
				<p style="margin:0; font-weight:600;">✨ Studying your linked Personal Space tiles &amp; searching real retailers...</p>
				<p class="muted" style="margin:.35rem 0 0; font-size:.86rem;">
					Preparing try-on-ready garment cards so you can try on every discovery immediately!
				</p>
			</div>
		{/if}

		{#if !loading && displayedRecs.length === 0 && !discovering}
			<div class="card empty-explore">
				<h2 style="margin:0 0 .35rem; font-size:1.12rem;">
					{viewTab === 'wishlist' ? 'Your Wishlist is empty' : 'Ready to discover pieces made for your closet?'}
				</h2>
				<p class="muted" style="margin:0 0 .9rem; max-width:520px; font-size:.9rem;">
					{viewTab === 'wishlist'
						? 'Tap the heart on any discovery card to save it to your Wishlist and try it on later.'
						: 'Select your Personal Space tiles above, choose Match My Style or Fashionable New Ideas, and click Curate Picks — or ask for something specific below!'}
				</p>
				{#if viewTab === 'all'}
					<div class="quick-grid">
						{#each QUICK_REQUESTS as q (q)}
							<button type="button" class="quick-chip" onclick={() => discover(q)}>
								{q}
							</button>
						{/each}
					</div>
				{/if}
			</div>
		{:else if displayedRecs.length > 0}
			<div class="recs-grid">
				{#each displayedRecs as rec (rec.id)}
					<article class="card rec-card">
						<div class="studio-frame rec-photo">
							{#if rec.display_image_url}
								<img src={rec.display_image_url} alt={rec.title} loading="lazy" />
							{:else}
								<span class="muted" style="font-size:.82rem;">{rec.title}</span>
							{/if}
							<button
								type="button"
								class="wish-btn"
								class:saved={rec.saved_wishlist}
								aria-label="Toggle wishlist"
								onclick={() => toggleWishlist(rec)}
							>
								{rec.saved_wishlist ? '♥' : '♡'}
							</button>
							<span class="slot-pill">{rec.garment_slot}</span>
						</div>

						<div class="rec-body">
							<div class="row" style="gap:.35rem; margin-bottom:.2rem;">
								<span class="brand-tag">{rec.brand || rec.retailer}</span>
								<div class="spacer"></div>
								{#if rec.price_estimate}
									<strong style="font-size:.88rem; color:var(--accent);">{rec.price_estimate}</strong>
								{/if}
							</div>

							<h3 class="rec-title">{rec.title}</h3>
							{#if rec.color}
								<div class="muted" style="font-size:.78rem;">Color: {rec.color}</div>
							{/if}

							{#if rec.why_it_fits}
								<p class="rec-why">{rec.why_it_fits}</p>
							{/if}

							{#if rec.style_tags?.length}
								<div class="row" style="gap:.3rem; margin-top:.35rem;">
									{#each rec.style_tags.slice(0, 3) as tg (tg)}
										<span class="pill" style="font-size:.7rem; padding:.14rem .45rem;">{tg}</span>
									{/each}
								</div>
							{/if}

							<div class="rec-actions">
								<a
									class="btn btn-primary btn-sm"
									style="flex:1;"
									href={`/try-on?explore_id=${encodeURIComponent(rec.id)}`}
								>
									👗 Try On Me
								</a>
								<a
									class="btn btn-sm"
									href={rec.affiliate_ready_url || rec.product_url}
									target="_blank"
									rel="noopener noreferrer"
								>
									Shop ↗
								</a>
								<button
									type="button"
									class="btn btn-sm"
									aria-label="Dismiss"
									onclick={() => deleteRec(rec.id)}
								>
									×
								</button>
							</div>
						</div>
					</article>
				{/each}
			</div>
		{/if}
	</div>

	<div class="composer-dock">
		<AiChatComposer
			bind:value={promptText}
			bind:selectedModel={selectedModel}
			models={AI_COMPOSER_MODELS}
			loading={discovering}
			allowAttachments={false}
			placeholder="Ask your AI shopper... (e.g. Fall date-night tops under $80, or cozy boots to match my jeans)"
			onSend={({ text, model }) => discover(text, model)}
		/>
	</div>
</div>

<style>
	.explore-shell {
		display: flex;
		flex-direction: column;
		min-height: calc(100dvh - 115px);
	}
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
	.controls-card {
		padding: 0.9rem;
	}
	.mode-row {
		display: flex;
		align-items: center;
		flex-wrap: wrap;
		gap: 0.55rem;
	}
	.mode-toggle {
		display: inline-flex;
		padding: 3px;
		border-radius: var(--r-pill);
		background: var(--surface-subtle);
		border: 1px solid var(--border-subtle);
	}
	.mode-toggle button {
		border: none;
		background: transparent;
		padding: 0.36rem 0.8rem;
		border-radius: var(--r-pill);
		font-size: 0.83rem;
		font-weight: 600;
		color: var(--text-muted);
		cursor: pointer;
	}
	.mode-toggle button.active {
		background: var(--accent);
		color: var(--accent-ink);
	}
	.profile-card {
		background: linear-gradient(135deg, var(--surface) 0%, var(--accent-soft) 100%);
		border-color: color-mix(in oklab, var(--accent) 26%, transparent);
	}
	.explore-feed {
		flex: 1;
		padding: 0.9rem 0 1.25rem;
		display: flex;
		flex-direction: column;
		gap: 0.9rem;
	}
	.empty-explore {
		text-align: center;
		padding: 2rem 1.25rem;
		display: flex;
		flex-direction: column;
		align-items: center;
	}
	.quick-grid {
		display: grid;
		grid-template-columns: 1fr;
		gap: 0.5rem;
		width: 100%;
		max-width: 680px;
	}
	@media (min-width: 640px) {
		.quick-grid {
			grid-template-columns: 1fr 1fr;
		}
	}
	.quick-chip {
		text-align: left;
		padding: 0.7rem 0.85rem;
		border-radius: var(--r-md);
		border: 1px solid var(--border-subtle);
		background: var(--surface-subtle);
		color: var(--text);
		font-size: 0.86rem;
		cursor: pointer;
	}
	.quick-chip:hover {
		background: var(--hover);
	}
	.recs-grid {
		display: grid;
		grid-template-columns: 1fr;
		gap: 0.9rem;
	}
	@media (min-width: 600px) {
		.recs-grid {
			grid-template-columns: repeat(2, minmax(0, 1fr));
		}
	}
	@media (min-width: 960px) {
		.recs-grid {
			grid-template-columns: repeat(3, minmax(0, 1fr));
		}
	}
	.rec-card {
		padding: 0;
		overflow: hidden;
		display: flex;
		flex-direction: column;
	}
	.rec-photo {
		aspect-ratio: 4 / 5;
		padding: 0.75rem;
	}
	.rec-photo img {
		width: 100%;
		height: 100%;
		object-fit: contain;
	}
	.wish-btn {
		position: absolute;
		top: 8px;
		right: 8px;
		width: 34px;
		height: 34px;
		border-radius: 999px;
		border: 1px solid var(--border-subtle);
		background: rgba(253, 251, 247, 0.92);
		color: var(--text-muted);
		font-size: 1rem;
		cursor: pointer;
		display: grid;
		place-items: center;
	}
	.wish-btn.saved {
		color: #be123c;
	}
	.slot-pill {
		position: absolute;
		bottom: 8px;
		left: 8px;
		font-size: 0.7rem;
		font-weight: 700;
		text-transform: capitalize;
		padding: 0.16rem 0.5rem;
		border-radius: var(--r-pill);
		background: rgba(39, 32, 25, 0.72);
		color: #fff;
	}
	.rec-body {
		padding: 0.8rem;
		border-top: 1px solid var(--border-subtle);
		display: flex;
		flex-direction: column;
		flex: 1;
	}
	.brand-tag {
		font-size: 0.76rem;
		font-weight: 700;
		text-transform: uppercase;
		letter-spacing: 0.04em;
		color: var(--text-muted);
	}
	.rec-title {
		margin: 0;
		font-size: 0.98rem;
		line-height: 1.28;
	}
	.rec-why {
		margin: 0.42rem 0 0;
		font-size: 0.84rem;
		line-height: 1.42;
		color: var(--text-muted);
		flex: 1;
	}
	.rec-actions {
		display: flex;
		gap: 0.4rem;
		margin-top: 0.75rem;
	}
	.composer-dock {
		position: sticky;
		bottom: calc(0.6rem + var(--safe-bottom));
		z-index: 15;
		padding-top: 0.4rem;
	}
</style>
