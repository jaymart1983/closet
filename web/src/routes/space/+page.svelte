<script lang="ts">
	import { onDestroy, onMount } from 'svelte';
	import {
		apiFetch,
		type SharedAlbumPhoto,
		type SpaceBlock,
		type SpaceBlockType,
		type SpaceTile
	} from '$lib/api';

	let tiles = $state<SpaceTile[]>([]);
	let loading = $state(true);
	let errorMsg = $state('');
	let okMsg = $state('');
	let savingTileId = $state<string | null>(null);
	let activePasteTileId = $state<string | null>(null);

	// New tile modal state
	let showNewTile = $state(false);
	let newTitle = $state('');
	let newIcon = $state('✨');
	let newAccent = $state('teal');
	let newDesc = $state('');

	// Per-tile transient UI state
	let editingTileId = $state<string | null>(null);
	let newChecklistText = $state<Record<string, string>>({});
	let albumPreviews = $state<Record<string, SharedAlbumPhoto[]>>({});
	let loadingAlbumBlockId = $state<string | null>(null);

	const ICON_CHOICES = ['✨', '👗', '🧳', '👜', '👠', '🌿', '💄', '📌', '🎨', '☀️', '❄️', '💍'];
	const ACCENT_CHOICES = [
		{ id: 'teal', hex: '#0f766e' },
		{ id: 'rose', hex: '#be123c' },
		{ id: 'amber', hex: '#b45309' },
		{ id: 'violet', hex: '#6d28d9' },
		{ id: 'emerald', hex: '#047857' },
		{ id: 'blue', hex: '#1d4ed8' }
	];

	function accentHex(id: string): string {
		return ACCENT_CHOICES.find((a) => a.id === id)?.hex ?? '#0f766e';
	}

	async function loadTiles() {
		loading = true;
		errorMsg = '';
		try {
			const res = await apiFetch<{ tiles: SpaceTile[] }>('/api/space/tiles');
			tiles = res.tiles ?? [];
			if (tiles.length > 0 && !activePasteTileId) {
				activePasteTileId = tiles[0].id;
			}
		} catch (e) {
			errorMsg = e instanceof Error ? e.message : 'Could not load Personal Space';
		} finally {
			loading = false;
		}
	}

	function handleWindowPaste(e: ClipboardEvent) {
		const files = e.clipboardData?.files ? Array.from(e.clipboardData.files) : [];
		const imgs = files.filter((f) => f.type.startsWith('image/'));
		if (imgs.length === 0) return;
		const targetId = activePasteTileId || tiles[0]?.id;
		if (!targetId) return;
		e.preventDefault();
		uploadPhotoToTile(targetId, imgs[0]);
	}

	onMount(() => {
		loadTiles();
		window.addEventListener('paste', handleWindowPaste);
	});

	onDestroy(() => {
		if (typeof window !== 'undefined') {
			window.removeEventListener('paste', handleWindowPaste);
		}
	});

	function showToast(msg: string) {
		okMsg = msg;
		setTimeout(() => {
			if (okMsg === msg) okMsg = '';
		}, 3200);
	}

	async function createTile(e: Event) {
		e.preventDefault();
		if (!newTitle.trim()) return;
		errorMsg = '';
		try {
			const res = await apiFetch<{ tile: SpaceTile }>('/api/space/tiles', {
				method: 'POST',
				body: JSON.stringify({
					title: newTitle.trim(),
					icon: newIcon,
					color_accent: newAccent,
					description: newDesc.trim(),
					blocks: [
						{
							id: `blk-${Date.now()}`,
							type: 'text',
							title: 'Notes',
							content: ''
						}
					]
				})
			});
			tiles = [...tiles, res.tile];
			activePasteTileId = res.tile.id;
			showNewTile = false;
			newTitle = '';
			newDesc = '';
			showToast(`Created "${res.tile.title}" tile!`);
		} catch (err) {
			errorMsg = err instanceof Error ? err.message : 'Could not create tile';
		}
	}

	async function persistTile(tile: SpaceTile) {
		savingTileId = tile.id;
		errorMsg = '';
		try {
			const res = await apiFetch<{ tile: SpaceTile }>(`/api/space/tiles/${tile.id}`, {
				method: 'PATCH',
				body: JSON.stringify({
					title: tile.title,
					icon: tile.icon,
					color_accent: tile.color_accent,
					description: tile.description,
					pinned: tile.pinned,
					blocks: tile.blocks
				})
			});
			tiles = tiles.map((t) => (t.id === res.tile.id ? res.tile : t));
		} catch (err) {
			errorMsg = err instanceof Error ? err.message : 'Could not save tile';
		} finally {
			savingTileId = null;
		}
	}

	async function deleteTile(tile: SpaceTile) {
		if (!confirm(`Delete tile "${tile.title}" and its blocks?`)) return;
		try {
			await apiFetch(`/api/space/tiles/${tile.id}`, { method: 'DELETE' });
			tiles = tiles.filter((t) => t.id !== tile.id);
			showToast(`Deleted "${tile.title}".`);
		} catch (err) {
			errorMsg = err instanceof Error ? err.message : 'Could not delete tile';
		}
	}

	function togglePin(tile: SpaceTile) {
		const updated = { ...tile, pinned: !tile.pinned };
		tiles = tiles.map((t) => (t.id === tile.id ? updated : t));
		persistTile(updated);
	}

	function addBlock(tile: SpaceTile, type: SpaceBlockType) {
		const id = `blk-${Date.now()}-${Math.random().toString(36).slice(2, 6)}`;
		let block: SpaceBlock;
		switch (type) {
			case 'checklist':
				block = { id, type: 'checklist', title: 'Checklist', items: [] };
				break;
			case 'link':
				block = { id, type: 'link', title: 'Saved Link', url: '', content: '' };
				break;
			case 'album_link':
				block = {
					id,
					type: 'album_link',
					title: 'Google Photos Shared Album',
					url: '',
					content: 'Paste a photos.app.goo.gl/... shared album link'
				};
				break;
			default:
				block = { id, type: 'text', title: 'Note', content: '' };
				break;
		}
		const updated = { ...tile, blocks: [...tile.blocks, block] };
		tiles = tiles.map((t) => (t.id === tile.id ? updated : t));
		persistTile(updated);
	}

	function removeBlock(tile: SpaceTile, blockId: string) {
		const updated = { ...tile, blocks: tile.blocks.filter((b) => b.id !== blockId) };
		tiles = tiles.map((t) => (t.id === tile.id ? updated : t));
		persistTile(updated);
	}

	function toggleChecklistItem(tile: SpaceTile, blockId: string, itemId: string) {
		const updated = {
			...tile,
			blocks: tile.blocks.map((b) =>
				b.id !== blockId
					? b
					: {
							...b,
							items: (b.items ?? []).map((it) =>
								it.id === itemId ? { ...it, checked: !it.checked } : it
							)
						}
			)
		};
		tiles = tiles.map((t) => (t.id === tile.id ? updated : t));
		persistTile(updated);
	}

	function addChecklistItem(tile: SpaceTile, blockId: string) {
		const key = `${tile.id}:${blockId}`;
		const text = (newChecklistText[key] ?? '').trim();
		if (!text) return;
		const updated = {
			...tile,
			blocks: tile.blocks.map((b) =>
				b.id !== blockId
					? b
					: {
							...b,
							items: [
								...(b.items ?? []),
								{ id: `ci-${Date.now()}`, text, checked: false }
							]
						}
			)
		};
		newChecklistText = { ...newChecklistText, [key]: '' };
		tiles = tiles.map((t) => (t.id === tile.id ? updated : t));
		persistTile(updated);
	}

	function removeChecklistItem(tile: SpaceTile, blockId: string, itemId: string) {
		const updated = {
			...tile,
			blocks: tile.blocks.map((b) =>
				b.id !== blockId
					? b
					: { ...b, items: (b.items ?? []).filter((it) => it.id !== itemId) }
			)
		};
		tiles = tiles.map((t) => (t.id === tile.id ? updated : t));
		persistTile(updated);
	}

	async function uploadPhotoToTile(tileId: string, file: File) {
		savingTileId = tileId;
		errorMsg = '';
		try {
			const fd = new FormData();
			fd.append('photo', file);
			const res = await apiFetch<{ tile: SpaceTile }>(`/api/space/tiles/${tileId}/photos`, {
				method: 'POST',
				body: fd
			});
			tiles = tiles.map((t) => (t.id === res.tile.id ? res.tile : t));
			showToast(`Added photo to "${res.tile.title}"!`);
		} catch (err) {
			errorMsg = err instanceof Error ? err.message : 'Photo upload failed';
		} finally {
			savingTileId = null;
		}
	}

	function handlePhotoFileInput(tileId: string, e: Event) {
		const input = e.currentTarget as HTMLInputElement;
		const files = input.files ? Array.from(input.files) : [];
		input.value = '';
		for (const f of files.slice(0, 8)) {
			uploadPhotoToTile(tileId, f);
		}
	}

	async function previewAlbumBlock(block: SpaceBlock) {
		if (!block.url?.trim()) return;
		loadingAlbumBlockId = block.id;
		errorMsg = '';
		try {
			const res = await apiFetch<{ photos: SharedAlbumPhoto[] }>('/api/import/shared-album/preview', {
				method: 'POST',
				body: JSON.stringify({ url: block.url.trim() })
			});
			albumPreviews = { ...albumPreviews, [block.id]: res.photos ?? [] };
			if ((res.photos ?? []).length === 0) {
				errorMsg = 'No photos found in that album link. Verify link sharing is enabled in Google Photos.';
			}
		} catch (err) {
			errorMsg = err instanceof Error ? err.message : 'Could not preview shared album';
		} finally {
			loadingAlbumBlockId = null;
		}
	}
</script>

<div class="page-header">
	<div>
		<h1 class="page-title">Personal Space</h1>
		<p class="page-subtitle">
			Organize albums, style notes, checklists &amp; inspo photos into customizable tiles — linked directly to your AI Routines, Stylist, Explore &amp; Packing Lists.
		</p>
	</div>
	<div class="row">
		<a class="btn btn-soft btn-sm" href="/routines">⚡ AI Routines</a>
		<a class="btn btn-soft btn-sm" href="/explore">🛍 Explore from Tiles</a>
		<button type="button" class="btn btn-primary btn-sm" onclick={() => (showNewTile = !showNewTile)}>
			{showNewTile ? 'Cancel' : '+ New Tile'}
		</button>
	</div>
</div>

{#if errorMsg}<div class="error-banner" style="margin-bottom:.85rem;">{errorMsg}</div>{/if}
{#if okMsg}<div class="ok-banner" style="margin-bottom:.85rem;">{okMsg}</div>{/if}

{#if showNewTile}
	<form class="card new-tile-card" onsubmit={createTile}>
		<h2 style="margin:0 0 .6rem; font-size:1.05rem;">Create Personal Space Tile</h2>
		<div class="new-tile-grid">
			<div>
				<label class="label" for="nt-title">Tile Name</label>
				<input
					id="nt-title"
					class="input"
					bind:value={newTitle}
					placeholder="e.g. Fall Capsule Inspo, Wishlist Links, Beach Trip..."
					required
				/>
			</div>
			<div>
				<label class="label" for="nt-desc">Short Description</label>
				<input
					id="nt-desc"
					class="input"
					bind:value={newDesc}
					placeholder="What belongs in this tile?"
				/>
			</div>
		</div>

		<div class="row" style="margin-top:.65rem;">
			<span class="label" style="margin:0;">Icon:</span>
			{#each ICON_CHOICES as ic (ic)}
				<button
					type="button"
					class="chip"
					class:active={newIcon === ic}
					onclick={() => (newIcon = ic)}
				>
					{ic}
				</button>
			{/each}
		</div>

		<div class="row" style="margin-top:.55rem;">
			<span class="label" style="margin:0;">Accent:</span>
			{#each ACCENT_CHOICES as ac (ac.id)}
				<button
					type="button"
					class="chip"
					class:active={newAccent === ac.id}
					onclick={() => (newAccent = ac.id)}
				>
					<span class="accent-dot" style="background:{ac.hex}"></span>
					{ac.id}
				</button>
			{/each}
			<div class="spacer"></div>
			<button type="submit" class="btn btn-primary btn-sm">Create Tile</button>
		</div>
	</form>
{/if}

{#if loading}
	<div class="card" style="text-align:center; padding:2.5rem;">
		<p class="muted" style="margin:0;">Opening your Personal Space...</p>
	</div>
{:else}
	<div class="tiles-grid">
		{#each tiles as tile (tile.id)}
			{@const isFocused = activePasteTileId === tile.id}
			<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
			<article
				class="card space-tile"
				class:paste-focused={isFocused}
				style={`--tile-accent:${accentHex(tile.color_accent)}`}
				onclick={() => (activePasteTileId = tile.id)}
				onkeydown={() => (activePasteTileId = tile.id)}
			>
				<div class="tile-accent-bar"></div>

				<header class="tile-head">
					<div class="tile-title-wrap">
						<span class="tile-icon">{tile.icon || '✨'}</span>
						<div style="min-width:0; flex:1;">
							{#if editingTileId === tile.id}
								<input
									class="input"
									style="padding:.3rem .5rem; font-weight:700; font-size:1rem;"
									bind:value={tile.title}
									onblur={() => persistTile(tile)}
								/>
							{:else}
								<h2 class="tile-title">{tile.title}</h2>
							{/if}
							{#if tile.description && editingTileId !== tile.id}
								<p class="tile-desc">{tile.description}</p>
							{/if}
						</div>
					</div>

					<div class="row" style="gap:.25rem; flex-shrink:0;">
						<button
							type="button"
							class="icon-mini"
							class:pinned={tile.pinned}
							title={tile.pinned ? 'Unpin tile' : 'Pin tile to top'}
							onclick={() => togglePin(tile)}
						>
							📌
						</button>
						<button
							type="button"
							class="icon-mini"
							title="Edit tile details"
							onclick={() => (editingTileId = editingTileId === tile.id ? null : tile.id)}
						>
							{editingTileId === tile.id ? '✓' : '✎'}
						</button>
						<button
							type="button"
							class="icon-mini"
							title="Delete tile"
							onclick={() => deleteTile(tile)}
						>
							🗑
						</button>
					</div>
				</header>

				{#if editingTileId === tile.id}
					<div class="tile-edit-bar">
						<input
							class="input"
							bind:value={tile.description}
							placeholder="Tile description..."
							onblur={() => persistTile(tile)}
						/>
						<div class="row" style="margin-top:.4rem;">
							{#each ACCENT_CHOICES as ac (ac.id)}
								<button
									type="button"
									class="swatch-pick"
									class:active={tile.color_accent === ac.id}
									style="background:{ac.hex}"
									aria-label={ac.id}
									onclick={() => {
										tile.color_accent = ac.id;
										persistTile(tile);
									}}
								></button>
							{/each}
							<div class="spacer"></div>
							<button
								type="button"
								class="btn btn-primary btn-sm"
								onclick={() => {
									persistTile(tile);
									editingTileId = null;
								}}
							>
								Done
							</button>
						</div>
					</div>
				{/if}

				<!-- Modular Blocks -->
				<div class="blocks-stack">
					{#each tile.blocks as blk (blk.id)}
						<div class="block-box">
							<div class="block-top">
								<span class="block-badge">
									{#if blk.type === 'album_link'}📸 Google Photos Album
									{:else if blk.type === 'checklist'}☑ Checklist
									{:else if blk.type === 'link'}🔗 Link
									{:else if blk.type === 'photo'}🖼 Photo
									{:else}📝 Note
									{/if}
								</span>
								<input
									class="block-title-input"
									bind:value={blk.title}
									placeholder="Block title..."
									onblur={() => persistTile(tile)}
								/>
								<button
									type="button"
									class="block-del"
									aria-label="Remove block"
									onclick={() => removeBlock(tile, blk.id)}
								>
									×
								</button>
							</div>

							{#if blk.type === 'text'}
								<textarea
									class="textarea block-textarea"
									rows="3"
									bind:value={blk.content}
									placeholder="Write style notes, measurements, outfit formulas, or ideas..."
									onblur={() => persistTile(tile)}
								></textarea>
							{:else if blk.type === 'album_link'}
								<div class="stack-sm">
									<div class="row">
										<input
											class="input"
											style="flex:1 1 180px; font-size:.86rem;"
											type="url"
											bind:value={blk.url}
											placeholder="https://photos.app.goo.gl/..."
											onblur={() => persistTile(tile)}
										/>
										<button
											type="button"
											class="btn btn-soft btn-sm"
											disabled={!blk.url?.trim() || loadingAlbumBlockId === blk.id}
											onclick={() => {
												persistTile(tile);
												previewAlbumBlock(blk);
											}}
										>
											{loadingAlbumBlockId === blk.id ? 'Checking...' : 'Preview'}
										</button>
									</div>
									{#if blk.content}
										<p class="muted" style="margin:0; font-size:.78rem;">{blk.content}</p>
									{/if}
									{#if albumPreviews[blk.id]?.length}
										<div class="album-strip">
											{#each albumPreviews[blk.id].slice(0, 8) as ph (ph.id)}
												<img src={ph.preview_url} alt="Album thumbnail" loading="lazy" />
											{/each}
											{#if albumPreviews[blk.id].length > 8}
												<span class="album-more">+{albumPreviews[blk.id].length - 8}</span>
											{/if}
										</div>
										<div class="row" style="margin-top:.25rem;">
											<span class="pill pill-ok">{albumPreviews[blk.id].length} photos linked</span>
											<div class="spacer"></div>
											<a class="btn btn-primary btn-sm" href="/routines">Sync via AI Routine →</a>
										</div>
									{/if}
								</div>
							{:else if blk.type === 'link'}
								<div class="stack-sm">
									<div class="row">
										<input
											class="input"
											style="flex:1 1 160px; font-size:.86rem;"
											type="url"
											bind:value={blk.url}
											placeholder="https://..."
											onblur={() => persistTile(tile)}
										/>
										{#if blk.url?.startsWith('https://')}
											<a
												class="btn btn-sm"
												href={blk.url}
												target="_blank"
												rel="noopener noreferrer"
											>
												Open ↗
											</a>
										{/if}
									</div>
								</div>
							{:else if blk.type === 'checklist'}
								<div class="checklist-block">
									{#each blk.items ?? [] as ci (ci.id)}
										<div class="ci-row" class:done={ci.checked}>
											<input
												type="checkbox"
												checked={ci.checked}
												onchange={() => toggleChecklistItem(tile, blk.id, ci.id)}
											/>
											<span class="ci-text">{ci.text}</span>
											<button
												type="button"
												class="block-del"
												aria-label="Remove checklist item"
												onclick={() => removeChecklistItem(tile, blk.id, ci.id)}
											>
												×
											</button>
										</div>
									{/each}
									<form
										class="row"
										style="margin-top:.35rem;"
										onsubmit={(e) => {
											e.preventDefault();
											addChecklistItem(tile, blk.id);
										}}
									>
										<input
											class="input"
											style="flex:1; padding:.38rem .6rem; font-size:.84rem;"
											value={newChecklistText[`${tile.id}:${blk.id}`] ?? ''}
											oninput={(e) =>
												(newChecklistText = {
													...newChecklistText,
													[`${tile.id}:${blk.id}`]: (e.currentTarget as HTMLInputElement).value
												})}
											placeholder="Add checklist item..."
										/>
										<button type="submit" class="btn btn-sm">+ Add</button>
									</form>
								</div>
							{:else if blk.type === 'photo'}
								{#if blk.image_url}
									<div class="photo-block-frame studio-frame">
										<img src={blk.image_url} alt={blk.title} loading="lazy" />
									</div>
								{/if}
							{/if}
						</div>
					{/each}
				</div>

				<!-- Add Block Footer -->
				<footer class="tile-footer">
					<button type="button" class="add-pill" onclick={() => addBlock(tile, 'text')}>+ Note</button>
					<button type="button" class="add-pill" onclick={() => addBlock(tile, 'checklist')}>+ Checklist</button>
					<button type="button" class="add-pill" onclick={() => addBlock(tile, 'album_link')}>+ Album Link</button>
					<button type="button" class="add-pill" onclick={() => addBlock(tile, 'link')}>+ Link</button>
					<label class="add-pill" style="cursor:pointer;">
						+ Photo
						<input
							type="file"
							accept="image/*"
							multiple
							hidden
							onchange={(e) => handlePhotoFileInput(tile.id, e)}
						/>
					</label>
					{#if savingTileId === tile.id}
						<span class="muted" style="font-size:.74rem; margin-left:auto;">Saving...</span>
					{:else if isFocused}
						<span class="muted" style="font-size:.72rem; margin-left:auto;">Tip: Ctrl/⌘+V pastes a photo here</span>
					{/if}
				</footer>
			</article>
		{/each}
	</div>
{/if}

<style>
	.new-tile-card {
		margin-bottom: 1rem;
		padding: 1.05rem;
	}
	.new-tile-grid {
		display: grid;
		grid-template-columns: 1fr;
		gap: 0.65rem;
	}
	@media (min-width: 640px) {
		.new-tile-grid {
			grid-template-columns: 1fr 1.4fr;
		}
	}
	.accent-dot {
		width: 11px;
		height: 11px;
		border-radius: 999px;
		display: inline-block;
	}
	.tiles-grid {
		display: grid;
		grid-template-columns: 1fr;
		gap: 1rem;
		align-items: start;
	}
	@media (min-width: 820px) {
		.tiles-grid {
			grid-template-columns: repeat(2, minmax(0, 1fr));
		}
	}
	.space-tile {
		position: relative;
		overflow: hidden;
		padding: 0;
		display: flex;
		flex-direction: column;
		transition: box-shadow var(--dur-fast) var(--ease-out), border-color var(--dur-fast) var(--ease-out);
	}
	.space-tile.paste-focused {
		border-color: color-mix(in oklab, var(--tile-accent, var(--accent)) 45%, var(--border-subtle));
		box-shadow: var(--shadow-md);
	}
	.tile-accent-bar {
		height: 4px;
		width: 100%;
		background: var(--tile-accent, var(--accent));
	}
	.tile-head {
		display: flex;
		align-items: flex-start;
		justify-content: space-between;
		gap: 0.6rem;
		padding: 0.9rem 1rem 0.55rem;
	}
	.tile-title-wrap {
		display: flex;
		align-items: flex-start;
		gap: 0.55rem;
		min-width: 0;
		flex: 1;
	}
	.tile-icon {
		font-size: 1.45rem;
		line-height: 1.1;
		flex-shrink: 0;
	}
	.tile-title {
		margin: 0;
		font-size: 1.08rem;
		line-height: 1.25;
	}
	.tile-desc {
		margin: 0.2rem 0 0;
		font-size: 0.82rem;
		color: var(--text-muted);
		line-height: 1.35;
	}
	.icon-mini {
		width: 30px;
		height: 30px;
		border-radius: 8px;
		border: 1px solid transparent;
		background: transparent;
		cursor: pointer;
		font-size: 0.86rem;
		display: grid;
		place-items: center;
		color: var(--text-muted);
	}
	.icon-mini:hover {
		background: var(--hover);
		color: var(--text);
	}
	.icon-mini.pinned {
		background: var(--accent-soft);
		color: var(--accent);
	}
	.tile-edit-bar {
		padding: 0 1rem 0.75rem;
	}
	.swatch-pick {
		width: 22px;
		height: 22px;
		border-radius: 999px;
		border: 2px solid transparent;
		cursor: pointer;
	}
	.swatch-pick.active {
		outline: 2px solid var(--text);
		outline-offset: 2px;
	}
	.blocks-stack {
		padding: 0.2rem 1rem 0.75rem;
		display: flex;
		flex-direction: column;
		gap: 0.65rem;
	}
	.block-box {
		background: var(--surface-subtle);
		border: 1px solid var(--border-subtle);
		border-radius: var(--r-md);
		padding: 0.65rem;
		display: flex;
		flex-direction: column;
		gap: 0.45rem;
	}
	.block-top {
		display: flex;
		align-items: center;
		gap: 0.45rem;
	}
	.block-badge {
		font-size: 0.7rem;
		font-weight: 700;
		padding: 0.14rem 0.45rem;
		border-radius: var(--r-pill);
		background: var(--surface-raised);
		color: var(--text-muted);
		border: 1px solid var(--border-subtle);
		white-space: nowrap;
	}
	.block-title-input {
		flex: 1;
		min-width: 0;
		border: none;
		background: transparent;
		font-weight: 600;
		font-size: 0.88rem;
		color: var(--text);
		padding: 0.1rem 0.25rem;
	}
	.block-title-input:focus {
		outline: 1px solid var(--accent);
		border-radius: 6px;
		background: var(--surface-raised);
	}
	.block-del {
		border: none;
		background: transparent;
		color: var(--text-muted);
		font-size: 1.05rem;
		cursor: pointer;
		padding: 0.05rem 0.3rem;
		line-height: 1;
	}
	.block-del:hover {
		color: var(--danger);
	}
	.block-textarea {
		font-size: 0.88rem;
		line-height: 1.45;
		resize: vertical;
	}
	.stack-sm {
		display: flex;
		flex-direction: column;
		gap: 0.4rem;
	}
	.album-strip {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(52px, 1fr));
		gap: 0.35rem;
	}
	.album-strip img {
		width: 100%;
		aspect-ratio: 1;
		object-fit: cover;
		border-radius: 6px;
		border: 1px solid var(--border-subtle);
	}
	.album-more {
		display: grid;
		place-items: center;
		aspect-ratio: 1;
		border-radius: 6px;
		background: var(--surface-raised);
		border: 1px solid var(--border-subtle);
		font-size: 0.78rem;
		font-weight: 700;
		color: var(--text-muted);
	}
	.checklist-block {
		display: flex;
		flex-direction: column;
		gap: 0.32rem;
	}
	.ci-row {
		display: flex;
		align-items: center;
		gap: 0.48rem;
		font-size: 0.87rem;
	}
	.ci-row.done .ci-text {
		text-decoration: line-through;
		color: var(--text-muted);
	}
	.ci-row input[type='checkbox'] {
		width: 16px;
		height: 16px;
		accent-color: var(--tile-accent, var(--accent));
		flex-shrink: 0;
	}
	.ci-text {
		flex: 1;
		min-width: 0;
	}
	.photo-block-frame {
		border-radius: var(--r-md);
		max-height: 240px;
		padding: 0.4rem;
	}
	.photo-block-frame img {
		max-height: 224px;
		max-width: 100%;
		object-fit: contain;
		border-radius: 6px;
	}
	.tile-footer {
		display: flex;
		align-items: center;
		flex-wrap: wrap;
		gap: 0.35rem;
		padding: 0.65rem 1rem 0.8rem;
		border-top: 1px solid var(--border-subtle);
		background: var(--surface-raised);
	}
	.add-pill {
		display: inline-flex;
		align-items: center;
		padding: 0.25rem 0.6rem;
		border-radius: var(--r-pill);
		border: 1px solid var(--border-subtle);
		background: var(--surface);
		color: var(--text);
		font-size: 0.76rem;
		font-weight: 600;
		cursor: pointer;
	}
	.add-pill:hover {
		background: var(--accent-soft);
		border-color: var(--accent);
		color: var(--accent);
	}
</style>
