<script lang="ts">
	import { onMount } from 'svelte';
	import {
		apiFetch,
		ApiError,
		COLOR_SWATCHES,
		GARMENT_SLOTS,
		matchesColorSwatch,
		type ExploreRecommendation,
		type GarmentSlot,
		type TryOnAvatar,
		type TryOnSelectedItem,
		type TryOnSession,
		type WardrobeItem
	} from '$lib/api';

	let avatars = $state<TryOnAvatar[]>([]);
	let activeAvatar = $state<TryOnAvatar | null>(null);
	let sessions = $state<TryOnSession[]>([]);
	let activeSession = $state<TryOnSession | null>(null);

	let closetItems = $state<WardrobeItem[]>([]);
	let exploreItems = $state<ExploreRecommendation[]>([]);

	// Selected garment stack to try on
	let selectedItems = $state<TryOnSelectedItem[]>([]);

	// Side panel filters
	let panelTab = $state<'closet' | 'explore'>('closet');
	let slotFilter = $state<'all' | GarmentSlot>('all');
	let colorFilter = $state<string>('all');
	let search = $state('');

	// Stage & modal states
	let loading = $state(true);
	let rendering = $state(false);
	let showModelModal = $state(false);
	let avatarLabel = $state('My Fitting Model');
	let uploadingAvatar = $state(false);
	let preparingAvatar = $state(false);
	let safetyHint = $state('');
	let errorMsg = $state('');
	let okMsg = $state('');

	async function loadAll() {
		loading = true;
		errorMsg = '';
		try {
			const [avRes, sessRes, clRes, exRes] = await Promise.all([
				apiFetch<{ avatars: TryOnAvatar[] }>('/api/tryon/avatars'),
				apiFetch<{ sessions: TryOnSession[] }>('/api/tryon/sessions'),
				apiFetch<{ items: WardrobeItem[] }>('/api/items'),
				apiFetch<{ recommendations: ExploreRecommendation[] }>('/api/explore/recommendations')
			]);
			avatars = avRes.avatars ?? [];
			activeAvatar = avatars.find((a) => a.is_default) ?? avatars[0] ?? null;
			sessions = sessRes.sessions ?? [];
			closetItems = clRes.items ?? [];
			exploreItems = exRes.recommendations ?? [];

			// Handle deep-links from Closet (?item_id=), Stylist (?item_ids=), or Explore (?explore_id=)
			if (typeof window !== 'undefined') {
				const params = new URLSearchParams(window.location.search);
				const itemId = params.get('item_id');
				const itemIds = params.get('item_ids');
				const exploreId = params.get('explore_id');

				const initial: TryOnSelectedItem[] = [];
				if (itemId) {
					const found = closetItems.find((i) => i.id === itemId);
					if (found) {
						initial.push({
							source: 'closet',
							id: found.id,
							slot: found.garment_slot,
							title: found.title,
							image_url: found.active_image_url
						});
					}
				}
				if (itemIds) {
					for (const id of itemIds.split(',').map((s) => s.trim()).filter(Boolean)) {
						const found = closetItems.find((i) => i.id === id);
						if (found && !initial.some((x) => x.source === 'closet' && x.id === found.id)) {
							initial.push({
								source: 'closet',
								id: found.id,
								slot: found.garment_slot,
								title: found.title,
								image_url: found.active_image_url
							});
						}
					}
				}
				if (exploreId) {
					const found = exploreItems.find((e) => e.id === exploreId);
					if (found) {
						panelTab = 'explore';
						initial.push({
							source: 'explore',
							id: found.id,
							slot: found.garment_slot,
							title: found.title,
							image_url: found.display_image_url
						});
					}
				}
				if (initial.length > 0) {
					selectedItems = initial.slice(0, 6);
				}
			}
		} catch (e) {
			errorMsg = e instanceof Error ? e.message : 'Failed to load Fitting Room';
		} finally {
			loading = false;
		}
	}

	onMount(loadAll);

	const filteredCloset = $derived(
		closetItems.filter((it) => {
			if (slotFilter !== 'all' && it.garment_slot !== slotFilter) return false;
			if (!matchesColorSwatch(it.colors, colorFilter)) return false;
			const q = search.trim().toLowerCase();
			if (q) {
				const hay = [it.title, it.garment_slot, it.subcategory, ...(it.colors || []), ...(it.tags || [])]
					.join(' ')
					.toLowerCase();
				if (!hay.includes(q)) return false;
			}
			return true;
		})
	);

	const filteredExplore = $derived(
		exploreItems.filter((rec) => {
			if (slotFilter !== 'all' && rec.garment_slot !== slotFilter) return false;
			if (!matchesColorSwatch(rec.color, colorFilter)) return false;
			const q = search.trim().toLowerCase();
			if (q) {
				const hay = [rec.title, rec.brand, rec.retailer, rec.garment_slot, rec.color, ...(rec.style_tags || [])]
					.join(' ')
					.toLowerCase();
				if (!hay.includes(q)) return false;
			}
			return true;
		})
	);

	function isSelected(source: 'closet' | 'explore', id: string): boolean {
		return selectedItems.some((s) => s.source === source && s.id === id);
	}

	function toggleGarment(item: TryOnSelectedItem) {
		if (isSelected(item.source, item.id)) {
			selectedItems = selectedItems.filter((s) => !(s.source === item.source && s.id === item.id));
		} else {
			if (selectedItems.length >= 6) {
				errorMsg = 'You can layer up to 6 garments at a time.';
				return;
			}
			errorMsg = '';
			selectedItems = [...selectedItems, item];
		}
	}

	function removeSelected(source: 'closet' | 'explore', id: string) {
		selectedItems = selectedItems.filter((s) => !(s.source === source && s.id === id));
	}

	async function handleAvatarUpload(e: Event) {
		const input = e.currentTarget as HTMLInputElement;
		const file = input.files?.[0];
		input.value = '';
		if (!file || uploadingAvatar) return;

		uploadingAvatar = true;
		errorMsg = '';
		safetyHint = '';
		try {
			const fd = new FormData();
			fd.append('photo', file);
			fd.append('label', avatarLabel.trim() || 'My Fitting Model');
			const res = await apiFetch<{ avatar: TryOnAvatar }>('/api/tryon/avatars', {
				method: 'POST',
				body: fd
			});
			avatars = [res.avatar, ...avatars];
			activeAvatar = res.avatar;
			activeSession = null;
			okMsg = 'Full-body photo uploaded privately! Click "Prepare Studio Basewear" for seamless try-on layering.';
		} catch (err) {
			errorMsg = err instanceof Error ? err.message : 'Upload failed';
		} finally {
			uploadingAvatar = false;
		}
	}

	async function prepareAvatar(mode: 'full' | 'lighting_only') {
		if (!activeAvatar || preparingAvatar) return;
		preparingAvatar = true;
		errorMsg = '';
		safetyHint = '';
		okMsg = '';
		try {
			const res = await apiFetch<{ avatar: TryOnAvatar }>(`/api/tryon/avatars/${activeAvatar.id}/prepare`, {
				method: 'POST',
				body: JSON.stringify({ mode })
			});
			avatars = avatars.map((a) => (a.id === res.avatar.id ? res.avatar : a));
			activeAvatar = res.avatar;
			activeSession = null;
			okMsg = res.avatar.prep_notes || 'Fitting Room model prepared!';
		} catch (err) {
			if (err instanceof ApiError && err.status === 422) {
				safetyHint = err.message;
			} else {
				errorMsg = err instanceof Error ? err.message : 'Could not prepare avatar';
			}
		} finally {
			preparingAvatar = false;
		}
	}

	async function switchAvatarVariant(variant: 'prepared' | 'original') {
		if (!activeAvatar) return;
		try {
			const res = await apiFetch<{ avatar: TryOnAvatar }>(`/api/tryon/avatars/${activeAvatar.id}`, {
				method: 'PATCH',
				body: JSON.stringify({ active_variant: variant })
			});
			avatars = avatars.map((a) => (a.id === res.avatar.id ? res.avatar : a));
			activeAvatar = res.avatar;
		} catch {
			// ignore
		}
	}

	async function deleteAvatar(id: string) {
		if (!confirm('Delete this fitting model photo?')) return;
		await apiFetch(`/api/tryon/avatars/${id}`, { method: 'DELETE' });
		avatars = avatars.filter((a) => a.id !== id);
		if (activeAvatar?.id === id) {
			activeAvatar = avatars[0] ?? null;
		}
	}

	async function runTryOn() {
		if (!activeAvatar) {
			showModelModal = true;
			errorMsg = 'Upload your full-body fitting model photo first!';
			return;
		}
		if (selectedItems.length === 0 || rendering) return;

		rendering = true;
		errorMsg = '';
		safetyHint = '';
		okMsg = '';
		try {
			const res = await apiFetch<{ session: TryOnSession }>('/api/tryon/render', {
				method: 'POST',
				body: JSON.stringify({
					avatar_id: activeAvatar.id,
					selected_items: selectedItems
				})
			});
			sessions = [res.session, ...sessions];
			activeSession = res.session;
			okMsg = `Rendered "${res.session.name}"!`;
		} catch (err) {
			if (err instanceof ApiError && err.status === 422) {
				safetyHint = err.message;
			} else {
				errorMsg = err instanceof Error ? err.message : 'Virtual Try-On failed';
			}
		} finally {
			rendering = false;
		}
	}

	async function toggleSessionFavorite(sess: TryOnSession) {
		const res = await apiFetch<{ session: TryOnSession }>(`/api/tryon/sessions/${sess.id}`, {
			method: 'PATCH',
			body: JSON.stringify({ favorite: !sess.favorite })
		});
		sessions = sessions.map((s) => (s.id === res.session.id ? res.session : s));
		if (activeSession?.id === res.session.id) {
			activeSession = res.session;
		}
	}

	async function deleteSession(id: string) {
		if (!confirm('Delete this saved try-on look?')) return;
		await apiFetch(`/api/tryon/sessions/${id}`, { method: 'DELETE' });
		sessions = sessions.filter((s) => s.id !== id);
		if (activeSession?.id === id) {
			activeSession = null;
		}
	}

	function loadSessionLook(sess: TryOnSession) {
		activeSession = sess;
		selectedItems = [...(sess.selected_items ?? [])];
	}
</script>

<div class="page-header">
	<div>
		<h1 class="page-title">Virtual Fitting Room</h1>
		<p class="page-subtitle">
			Mix &amp; layer garments from <strong>My Closet</strong> and <strong>Explore</strong> right onto your studio fitting model.
		</p>
	</div>
	<div class="row">
		<button type="button" class="btn btn-soft btn-sm" onclick={() => (showModelModal = true)}>
			🪞 {activeAvatar ? 'Manage / Prep Model' : 'Upload Fitting Model'}
		</button>
	</div>
</div>

{#if errorMsg}<div class="error-banner" style="margin-bottom:.8rem;">{errorMsg}</div>{/if}
{#if safetyHint}
	<div class="card warn-callout" style="margin-bottom:.8rem;">
		<strong>Friendly Fitting Room Tip</strong>
		<p style="margin:.25rem 0 .55rem; font-size:.88rem;">{safetyHint}</p>
		{#if activeAvatar}
			<div class="row">
				<button
					type="button"
					class="btn btn-sm"
					disabled={preparingAvatar}
					onclick={() => prepareAvatar('lighting_only')}
				>
					💡 Try Studio Lighting &amp; Backdrop Only
				</button>
				<button type="button" class="btn btn-sm" onclick={() => (showModelModal = true)}>
					Upload Different Photo
				</button>
			</div>
		{/if}
	</div>
{/if}
{#if okMsg}<div class="ok-banner" style="margin-bottom:.8rem;">{okMsg}</div>{/if}

{#if loading}
	<div class="card" style="text-align:center; padding:2.5rem;">
		<p class="muted" style="margin:0;">Stepping into your Fitting Room...</p>
	</div>
{:else}
	<div class="tryon-layout">
		<!-- Main Fitting Room Stage -->
		<section class="stage-col">
			<div class="card stage-card">
				<div class="stage-top row">
					{#if activeSession}
						<strong style="font-size:.95rem;">✨ {activeSession.name}</strong>
						<div class="spacer"></div>
						<button
							type="button"
							class="btn btn-sm"
							onclick={() => (activeSession = null)}
						>
							Show Model
						</button>
						<button
							type="button"
							class="btn btn-sm"
							class:btn-soft={activeSession.favorite}
							onclick={() => activeSession && toggleSessionFavorite(activeSession)}
						>
							{activeSession.favorite ? '♥ Saved' : '♡ Save Look'}
						</button>
						<a
							class="btn btn-sm"
							href={activeSession.result_image_url}
							download={`closet-tryon-${activeSession.id}.png`}
						>
							↓
						</a>
					{:else if activeAvatar}
						<strong style="font-size:.95rem;">🪞 {activeAvatar.label}</strong>
						<div class="spacer"></div>
						{#if activeAvatar.has_prepared}
							<div class="mini-toggle">
								<button
									type="button"
									class:active={activeAvatar.active_variant === 'prepared'}
									onclick={() => switchAvatarVariant('prepared')}
								>
									Prepared
								</button>
								<button
									type="button"
									class:active={activeAvatar.active_variant === 'original'}
									onclick={() => switchAvatarVariant('original')}
								>
									Original
								</button>
							</div>
						{/if}
						<button type="button" class="btn btn-sm" onclick={() => (showModelModal = true)}>
							Prep / Change
						</button>
					{:else}
						<strong>Your Fitting Room Stage</strong>
					{/if}
				</div>

				<div class="stage-viewport studio-frame">
					{#if rendering}
						<div class="stage-overlay">
							<div class="stage-spinner"></div>
							<strong>Dressing your fitting model...</strong>
							<span class="muted" style="font-size:.84rem;">Layering {selectedItems.length} {selectedItems.length === 1 ? 'piece' : 'pieces'} naturally with studio lighting</span>
						</div>
					{/if}

					{#if activeSession}
						<img src={activeSession.result_image_url} alt={activeSession.name} class="stage-img" />
					{:else if activeAvatar}
						<img src={activeAvatar.active_image_url} alt={activeAvatar.label} class="stage-img" />
					{:else}
						<div class="stage-empty">
							<span style="font-size:2.4rem;">🪞</span>
							<h2 style="margin:.25rem 0; font-size:1.15rem;">Upload your private full-body photo</h2>
							<p class="muted" style="margin:0 0 .85rem; max-width:360px; font-size:.88rem;">
								Stored privately on your home server. Optionally click Studio Prep to even out lighting, clean the backdrop, and smooth basewear for crisp garment layering!
							</p>
							<button type="button" class="btn btn-primary" onclick={() => (showModelModal = true)}>
								Upload Fitting Model Photo
							</button>
						</div>
					{/if}
				</div>

				<!-- Active Selected Outfit Stack -->
				<div class="outfit-bar">
					<div class="row" style="margin-bottom:.45rem;">
						<strong style="font-size:.86rem;">
							Outfit Stack ({selectedItems.length}/6)
						</strong>
						<div class="spacer"></div>
						{#if selectedItems.length > 0}
							<button type="button" class="btn btn-sm" onclick={() => (selectedItems = [])}>
								Clear
							</button>
						{/if}
						<button
							type="button"
							class="btn btn-primary btn-sm"
							disabled={rendering || selectedItems.length === 0}
							onclick={runTryOn}
						>
							{rendering ? '✨ Rendering...' : `✨ Try On Selected (${selectedItems.length})`}
						</button>
					</div>

					{#if selectedItems.length === 0}
						<p class="muted" style="margin:0; font-size:.82rem;">
							Tap garments from the right panel (My Closet or Explore) to build an outfit stack.
						</p>
					{:else}
						<div class="selected-chips">
							{#each selectedItems as sel (`${sel.source}:${sel.id}`)}
								<div class="sel-chip">
									{#if sel.image_url}
										<img src={sel.image_url} alt={sel.title} />
									{/if}
									<div class="sel-chip-txt">
										<span>{sel.title}</span>
										<small>{sel.slot} · {sel.source}</small>
									</div>
									<button
										type="button"
										aria-label="Remove garment"
										onclick={() => removeSelected(sel.source, sel.id)}
									>
										×
									</button>
								</div>
							{/each}
						</div>
					{/if}
				</div>
			</div>

			<!-- Recent Try-On History Strip -->
			{#if sessions.length > 0}
				<div class="card history-card">
					<div class="row" style="margin-bottom:.55rem;">
						<h2 style="margin:0; font-size:.98rem;">Recent Try-On History ({sessions.length})</h2>
					</div>
					<div class="history-strip">
						{#each sessions as s (s.id)}
							<div class="hist-item" class:active={activeSession?.id === s.id}>
								<button
									type="button"
									class="hist-thumb studio-frame"
									onclick={() => loadSessionLook(s)}
								>
									<img src={s.result_image_url} alt={s.name} loading="lazy" />
									{#if s.favorite}<span class="hist-fav">♥</span>{/if}
								</button>
								<div class="hist-foot">
									<span title={s.name}>{s.name}</span>
									<button type="button" aria-label="Delete" onclick={() => deleteSession(s.id)}>×</button>
								</div>
							</div>
						{/each}
					</div>
				</div>
			{/if}
		</section>

		<!-- Filterable Garment Side Panel -->
		<aside class="card garment-panel">
			<div class="row" style="margin-bottom:.65rem;">
				<div class="panel-tabs">
					<button
						type="button"
						class:active={panelTab === 'closet'}
						onclick={() => (panelTab = 'closet')}
					>
						My Closet ({closetItems.length})
					</button>
					<button
						type="button"
						class:active={panelTab === 'explore'}
						onclick={() => (panelTab = 'explore')}
					>
						Explore / Shop ({exploreItems.length})
					</button>
				</div>
			</div>

			<input
				class="input"
				type="search"
				bind:value={search}
				placeholder="Search garments, brands, colors..."
				style="margin-bottom:.55rem;"
			/>

			<!-- Garment Slot Filter Pills -->
			<div class="chip-bar" style="margin-bottom:.45rem;">
				{#each GARMENT_SLOTS as sl (sl.id)}
					<button
						type="button"
						class="chip chip-sm"
						class:active={slotFilter === sl.id}
						onclick={() => (slotFilter = sl.id)}
					>
						{sl.label}
					</button>
				{/each}
			</div>

			<!-- Color Swatch Filter Strip -->
			<div class="swatch-bar" aria-label="Filter by color">
				<button
					type="button"
					class="swatch-all"
					class:active={colorFilter === 'all'}
					onclick={() => (colorFilter = 'all')}
				>
					All Colors
				</button>
				{#each COLOR_SWATCHES as sw (sw.id)}
					<button
						type="button"
						class="color-dot"
						class:active={colorFilter === sw.id}
						style={`background:${sw.hex}`}
						title={sw.label}
						aria-label={sw.label}
						onclick={() => (colorFilter = colorFilter === sw.id ? 'all' : sw.id)}
					></button>
				{/each}
			</div>

			<!-- Garment Grid -->
			<div class="panel-grid">
				{#if panelTab === 'closet'}
					{#if filteredCloset.length === 0}
						<div class="panel-empty">
							<p class="muted">No Closet pieces match these filters.</p>
							<a class="btn btn-sm" href="/import">+ Add Pieces</a>
						</div>
					{:else}
						{#each filteredCloset as it (it.id)}
							{@const sel = isSelected('closet', it.id)}
							<button
								type="button"
								class="pick-card"
								class:selected={sel}
								onclick={() =>
									toggleGarment({
										source: 'closet',
										id: it.id,
										slot: it.garment_slot,
										title: it.title,
										image_url: it.active_image_url
									})}
							>
								<div class="studio-frame pick-img">
									{#if it.active_image_url}
										<img src={it.active_image_url} alt={it.title} loading="lazy" />
									{/if}
									{#if sel}<span class="sel-badge">✓</span>{/if}
								</div>
								<div class="pick-meta">
									<span class="pick-title">{it.title}</span>
									<small>{it.garment_slot}</small>
								</div>
							</button>
						{/each}
					{/if}
				{:else}
					{#if filteredExplore.length === 0}
						<div class="panel-empty">
							<p class="muted">No Explore items yet — discover pieces matched to your Personal Space tiles!</p>
							<a class="btn btn-primary btn-sm" href="/explore">Open Explore &amp; Shop →</a>
						</div>
					{:else}
						{#each filteredExplore as rec (rec.id)}
							{@const sel = isSelected('explore', rec.id)}
							<button
								type="button"
								class="pick-card"
								class:selected={sel}
								onclick={() =>
									toggleGarment({
										source: 'explore',
										id: rec.id,
										slot: rec.garment_slot,
										title: rec.title,
										image_url: rec.display_image_url
									})}
							>
								<div class="studio-frame pick-img">
									{#if rec.display_image_url}
										<img src={rec.display_image_url} alt={rec.title} loading="lazy" />
									{/if}
									{#if sel}<span class="sel-badge">✓</span>{/if}
									{#if rec.saved_wishlist}<span class="wish-dot">♥</span>{/if}
								</div>
								<div class="pick-meta">
									<span class="pick-title">{rec.title}</span>
									<small>{rec.brand || rec.retailer} · {rec.price_estimate}</small>
								</div>
							</button>
						{/each}
					{/if}
				{/if}
			</div>
		</aside>
	</div>
{/if}

<!-- Upload & Prepare Fitting Model Modal -->
{#if showModelModal}
	<div class="modal-backdrop" role="dialog" aria-modal="true" aria-label="Manage Fitting Model">
		<div class="card modal-box">
			<div class="row" style="margin-bottom:.75rem;">
				<h2 style="margin:0; font-size:1.1rem;">🪞 Manage &amp; Prepare Fitting Model</h2>
				<div class="spacer"></div>
				<button type="button" class="btn btn-sm" onclick={() => (showModelModal = false)}>Close</button>
			</div>

			<div class="upload-box">
				<div class="row">
					<input
						class="input"
						style="flex:1 1 160px;"
						bind:value={avatarLabel}
						placeholder="Model label (e.g. Full Body Front)"
					/>
					<label class="btn btn-primary btn-sm">
						{uploadingAvatar ? 'Uploading...' : '📷 Upload Full-Body Photo'}
						<input
							type="file"
							accept="image/*"
							hidden
							disabled={uploadingAvatar}
							onchange={handleAvatarUpload}
						/>
					</label>
				</div>
				<p class="muted" style="margin:.45rem 0 0; font-size:.8rem;">
					Best results: Stand straight facing the camera in good light wearing fitted neutral clothes (or athleisure). Stored 100% privately on your home server.
				</p>
			</div>

			{#if activeAvatar}
				<div class="prep-compare">
					<div class="compare-pane">
						<span class="label">Original Photo</span>
						<div class="studio-frame compare-img">
							<img src={activeAvatar.original_image_url} alt="Original fitting model" />
						</div>
					</div>
					<div class="compare-pane">
						<span class="label">Studio Prepared Model</span>
						<div class="studio-frame compare-img">
							{#if activeAvatar.has_prepared && activeAvatar.prepared_image_url}
								<img src={activeAvatar.prepared_image_url} alt="Prepared fitting model" />
							{:else}
								<div class="muted" style="text-align:center; padding:1rem; font-size:.84rem;">
									Not prepared yet — click Studio Prep below to clean lighting, backdrop &amp; seamless neutral basewear!
								</div>
							{/if}
						</div>
					</div>
				</div>

				<div class="row" style="margin-top:.75rem;">
					<button
						type="button"
						class="btn btn-primary btn-sm"
						disabled={preparingAvatar}
						onclick={() => prepareAvatar('full')}
					>
						{preparingAvatar ? '✨ Preparing studio model...' : '✨ Prepare Studio Basewear & Lighting'}
					</button>
					<button
						type="button"
						class="btn btn-sm"
						disabled={preparingAvatar}
						onclick={() => prepareAvatar('lighting_only')}
					>
						💡 Lighting &amp; Backdrop Only
					</button>
				</div>
			{/if}

			{#if avatars.length > 0}
				<div style="margin-top:1rem; padding-top:.75rem; border-top:1px solid var(--border-subtle);">
					<span class="label">Saved Models ({avatars.length})</span>
					<div class="saved-avatars-row">
						{#each avatars as av (av.id)}
							<div class="av-pill" class:active={activeAvatar?.id === av.id}>
								<button type="button" class="av-select" onclick={() => (activeAvatar = av)}>
									<img src={av.active_image_url} alt={av.label} />
									<span>{av.label}</span>
								</button>
								<button type="button" class="av-del" onclick={() => deleteAvatar(av.id)}>×</button>
							</div>
						{/each}
					</div>
				</div>
			{/if}
		</div>
	</div>
{/if}

<style>
	.warn-callout {
		background: var(--warn-bg);
		border-color: color-mix(in oklab, var(--warn) 40%, transparent);
		color: var(--text);
	}
	.tryon-layout {
		display: grid;
		grid-template-columns: 1fr;
		gap: 1rem;
		align-items: start;
	}
	@media (min-width: 900px) {
		.tryon-layout {
			grid-template-columns: minmax(0, 1.12fr) minmax(320px, 0.95fr);
		}
	}
	.stage-col {
		display: flex;
		flex-direction: column;
		gap: 0.9rem;
		min-width: 0;
	}
	.stage-card {
		padding: 0.85rem;
		display: flex;
		flex-direction: column;
		gap: 0.75rem;
	}
	.mini-toggle {
		display: inline-flex;
		padding: 2px;
		border-radius: var(--r-pill);
		background: var(--surface-subtle);
		border: 1px solid var(--border-subtle);
	}
	.mini-toggle button {
		border: none;
		background: transparent;
		padding: 0.22rem 0.6rem;
		border-radius: var(--r-pill);
		font-size: 0.76rem;
		font-weight: 600;
		cursor: pointer;
		color: var(--text-muted);
	}
	.mini-toggle button.active {
		background: var(--surface-raised);
		color: var(--text);
		box-shadow: var(--shadow-sm);
	}
	.stage-viewport {
		aspect-ratio: 3 / 4;
		max-height: 620px;
		width: 100%;
		border-radius: var(--r-lg);
		border: 1px solid var(--border-subtle);
		padding: 0.5rem;
	}
	.stage-img {
		width: 100%;
		height: 100%;
		object-fit: contain;
		border-radius: 10px;
	}
	.stage-empty {
		text-align: center;
		padding: 1.5rem;
		display: flex;
		flex-direction: column;
		align-items: center;
	}
	.stage-overlay {
		position: absolute;
		inset: 0;
		z-index: 4;
		background: rgba(247, 243, 235, 0.86);
		backdrop-filter: blur(4px);
		display: flex;
		flex-direction: column;
		align-items: center;
		justify-content: center;
		gap: 0.45rem;
		text-align: center;
		padding: 1rem;
	}
	.stage-spinner {
		width: 34px;
		height: 34px;
		border-radius: 999px;
		border: 3px solid var(--accent-soft);
		border-top-color: var(--accent);
		animation: spin 0.8s linear infinite;
	}
	@keyframes spin {
		to { transform: rotate(360deg); }
	}
	.outfit-bar {
		padding-top: 0.65rem;
		border-top: 1px solid var(--border-subtle);
	}
	.selected-chips {
		display: flex;
		flex-wrap: wrap;
		gap: 0.4rem;
	}
	.sel-chip {
		display: inline-flex;
		align-items: center;
		gap: 0.4rem;
		padding: 0.25rem 0.45rem 0.25rem 0.28rem;
		border-radius: 10px;
		border: 1px solid var(--border-subtle);
		background: var(--surface-subtle);
		max-width: 210px;
	}
	.sel-chip img {
		width: 28px;
		height: 32px;
		object-fit: contain;
		border-radius: 6px;
		background: #fff;
	}
	.sel-chip-txt {
		display: flex;
		flex-direction: column;
		min-width: 0;
		font-size: 0.76rem;
		line-height: 1.15;
	}
	.sel-chip-txt span {
		font-weight: 600;
		white-space: nowrap;
		overflow: hidden;
		text-overflow: ellipsis;
	}
	.sel-chip-txt small {
		color: var(--text-muted);
		text-transform: capitalize;
	}
	.sel-chip button {
		border: none;
		background: transparent;
		cursor: pointer;
		color: var(--text-muted);
		font-size: 0.95rem;
	}
	.history-card {
		padding: 0.85rem;
	}
	.history-strip {
		display: flex;
		gap: 0.6rem;
		overflow-x: auto;
		padding-bottom: 0.25rem;
	}
	.hist-item {
		width: 108px;
		flex-shrink: 0;
		border: 2px solid transparent;
		border-radius: var(--r-md);
		overflow: hidden;
		background: var(--surface-subtle);
	}
	.hist-item.active {
		border-color: var(--accent);
	}
	.hist-thumb {
		width: 100%;
		aspect-ratio: 3 / 4;
		border: none;
		padding: 3px;
		cursor: pointer;
	}
	.hist-thumb img {
		width: 100%;
		height: 100%;
		object-fit: cover;
		border-radius: 6px;
	}
	.hist-fav {
		position: absolute;
		top: 4px;
		right: 5px;
		color: #be123c;
		font-size: 0.85rem;
	}
	.hist-foot {
		display: flex;
		align-items: center;
		gap: 0.2rem;
		padding: 0.25rem 0.35rem;
		font-size: 0.72rem;
	}
	.hist-foot span {
		flex: 1;
		white-space: nowrap;
		overflow: hidden;
		text-overflow: ellipsis;
	}
	.hist-foot button {
		border: none;
		background: transparent;
		color: var(--text-muted);
		cursor: pointer;
		padding: 0 2px;
	}
	.garment-panel {
		padding: 0.85rem;
		display: flex;
		flex-direction: column;
	}
	.panel-tabs {
		display: flex;
		width: 100%;
		padding: 3px;
		background: var(--surface-subtle);
		border: 1px solid var(--border-subtle);
		border-radius: var(--r-pill);
	}
	.panel-tabs button {
		flex: 1;
		border: none;
		background: transparent;
		padding: 0.36rem 0.6rem;
		border-radius: var(--r-pill);
		font-size: 0.82rem;
		font-weight: 600;
		color: var(--text-muted);
		cursor: pointer;
	}
	.panel-tabs button.active {
		background: var(--surface-raised);
		color: var(--text);
		box-shadow: var(--shadow-sm);
	}
	.chip-sm {
		padding: 0.28rem 0.65rem;
		font-size: 0.78rem;
	}
	.swatch-bar {
		display: flex;
		align-items: center;
		gap: 0.38rem;
		flex-wrap: wrap;
		margin-bottom: 0.65rem;
	}
	.swatch-all {
		border: 1px solid var(--border-subtle);
		background: var(--surface-subtle);
		color: var(--text-muted);
		font-size: 0.72rem;
		font-weight: 600;
		border-radius: var(--r-pill);
		padding: 0.16rem 0.5rem;
		cursor: pointer;
	}
	.swatch-all.active {
		background: var(--accent);
		color: var(--accent-ink);
		border-color: var(--accent);
	}
	.color-dot {
		width: 20px;
		height: 20px;
		border-radius: 999px;
		border: 1px solid rgba(0, 0, 0, 0.2);
		cursor: pointer;
		padding: 0;
	}
	.color-dot.active {
		outline: 2px solid var(--accent);
		outline-offset: 2px;
	}
	.panel-grid {
		display: grid;
		grid-template-columns: repeat(2, minmax(0, 1fr));
		gap: 0.55rem;
		max-height: 540px;
		overflow-y: auto;
		padding-right: 2px;
	}
	@media (min-width: 520px) and (max-width: 899px) {
		.panel-grid {
			grid-template-columns: repeat(3, minmax(0, 1fr));
		}
	}
	.panel-empty {
		grid-column: 1 / -1;
		text-align: center;
		padding: 1.5rem 0.75rem;
	}
	.pick-card {
		border: 2px solid var(--border-subtle);
		border-radius: var(--r-md);
		background: var(--surface-raised);
		padding: 0;
		overflow: hidden;
		text-align: left;
		cursor: pointer;
		transition: border-color var(--dur-fast) var(--ease-out);
	}
	.pick-card.selected {
		border-color: var(--accent);
		box-shadow: 0 0 0 2px var(--accent-soft);
	}
	.pick-img {
		aspect-ratio: 4 / 5;
		padding: 0.35rem;
	}
	.pick-img img {
		width: 100%;
		height: 100%;
		object-fit: contain;
	}
	.sel-badge {
		position: absolute;
		top: 6px;
		right: 6px;
		width: 22px;
		height: 22px;
		border-radius: 999px;
		background: var(--accent);
		color: #fff;
		font-size: 0.78rem;
		font-weight: 800;
		display: grid;
		place-items: center;
	}
	.wish-dot {
		position: absolute;
		top: 6px;
		left: 6px;
		color: #be123c;
		font-size: 0.85rem;
	}
	.pick-meta {
		padding: 0.38rem 0.5rem 0.48rem;
		border-top: 1px solid var(--border-subtle);
		display: flex;
		flex-direction: column;
		gap: 0.1rem;
	}
	.pick-title {
		font-size: 0.78rem;
		font-weight: 600;
		white-space: nowrap;
		overflow: hidden;
		text-overflow: ellipsis;
	}
	.pick-meta small {
		font-size: 0.7rem;
		color: var(--text-muted);
		text-transform: capitalize;
		white-space: nowrap;
		overflow: hidden;
		text-overflow: ellipsis;
	}
	.modal-backdrop {
		position: fixed;
		inset: 0;
		background: rgba(15, 23, 42, 0.55);
		backdrop-filter: blur(3px);
		display: grid;
		place-items: center;
		padding: 1rem;
		z-index: 230;
	}
	.modal-box {
		width: min(760px, 100%);
		max-height: 88dvh;
		overflow-y: auto;
		padding: 1.1rem;
	}
	.upload-box {
		background: var(--surface-subtle);
		border: 1px solid var(--border-subtle);
		border-radius: var(--r-md);
		padding: 0.75rem;
		margin-bottom: 0.85rem;
	}
	.prep-compare {
		display: grid;
		grid-template-columns: 1fr 1fr;
		gap: 0.75rem;
	}
	.compare-img {
		aspect-ratio: 3 / 4;
		border-radius: var(--r-md);
		border: 1px solid var(--border-subtle);
		padding: 0.35rem;
	}
	.compare-img img {
		width: 100%;
		height: 100%;
		object-fit: contain;
	}
	.saved-avatars-row {
		display: flex;
		flex-wrap: wrap;
		gap: 0.45rem;
	}
	.av-pill {
		display: inline-flex;
		align-items: center;
		border-radius: 10px;
		border: 1px solid var(--border-subtle);
		background: var(--surface-subtle);
		overflow: hidden;
	}
	.av-pill.active {
		border-color: var(--accent);
		background: var(--accent-soft);
	}
	.av-select {
		display: inline-flex;
		align-items: center;
		gap: 0.4rem;
		border: none;
		background: transparent;
		padding: 0.25rem 0.55rem 0.25rem 0.25rem;
		cursor: pointer;
		font-size: 0.82rem;
		font-weight: 600;
	}
	.av-select img {
		width: 28px;
		height: 36px;
		object-fit: cover;
		border-radius: 6px;
	}
	.av-del {
		border: none;
		background: transparent;
		padding: 0.25rem 0.45rem;
		cursor: pointer;
		color: var(--text-muted);
	}
</style>
