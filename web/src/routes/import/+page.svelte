<script lang="ts">
	import { onDestroy, onMount } from 'svelte';
	import {
		apiFetch,
		type SharedAlbumPhoto,
		type WardrobeItem
	} from '$lib/api';
	import ItemDetailModal from '$lib/components/ItemDetailModal.svelte';

	let uploading = $state(false);
	let uploadStatus = $state('');
	let errorMsg = $state('');
	let okMsg = $state('');
	let dragActive = $state(false);
	let recentItems = $state<WardrobeItem[]>([]);
	let inspectItem = $state<WardrobeItem | null>(null);

	// Shared Album Importer state (zero-auth!)
	let albumUrl = $state('');
	let previewingAlbum = $state(false);
	let albumPhotos = $state<SharedAlbumPhoto[]>([]);
	let selectedAlbumUrls = $state<Set<string>>(new Set());
	let importingAlbum = $state(false);

	async function checkWebShareInbox() {
		if (typeof window === 'undefined' || !('caches' in window)) return;
		const params = new URLSearchParams(window.location.search);
		if (params.get('shared') !== '1') return;

		try {
			const cache = await caches.open('closet-share-inbox');
			const metaRes = await cache.match('/__shared__/meta.json');
			if (!metaRes) return;
			const meta = (await metaRes.json()) as { count: number };
			const files: File[] = [];
			for (let i = 0; i < meta.count; i++) {
				const fRes = await cache.match(`/__shared__/file-${i}`);
				if (!fRes) continue;
				const blob = await fRes.blob();
				const rawName = fRes.headers.get('X-Share-Filename') || `shared-${i}.jpg`;
				files.push(new File([blob], decodeURIComponent(rawName), { type: blob.type || 'image/jpeg' }));
			}
			await caches.delete('closet-share-inbox');
			if (files.length > 0) {
				await uploadFiles(files, 'share');
			}
		} catch {
			// ignore share cache error
		}
	}

	function handleWindowPaste(e: ClipboardEvent) {
		const files = e.clipboardData?.files ? Array.from(e.clipboardData.files) : [];
		const images = files.filter((f) => f.type.startsWith('image/'));
		if (images.length > 0) {
			e.preventDefault();
			uploadFiles(images, 'upload');
		}
	}

	onMount(() => {
		checkWebShareInbox();
		window.addEventListener('paste', handleWindowPaste);
	});

	onDestroy(() => {
		if (typeof window !== 'undefined') {
			window.removeEventListener('paste', handleWindowPaste);
		}
	});

	async function uploadFiles(files: FileList | File[], sourceType: 'upload' | 'camera' | 'share') {
		const list = Array.from(files).filter((f) => f.size > 0);
		if (list.length === 0 || uploading) return;

		uploading = true;
		errorMsg = '';
		okMsg = '';
		uploadStatus = `Creating instant cutouts & AI tags for ${list.length} ${list.length === 1 ? 'photo' : 'photos'}...`;

		try {
			const fd = new FormData();
			fd.append('source_type', sourceType);
			for (const f of list) {
				fd.append('photos', f);
			}
			const res = await apiFetch<{ items: WardrobeItem[]; errors?: string[] }>('/api/items/upload', {
				method: 'POST',
				body: fd
			});
			recentItems = [...(res.items ?? []), ...recentItems];
			okMsg = `Imported ${res.items.length} ${res.items.length === 1 ? 'piece' : 'pieces'} with Instant Cutout & AI tags!`;
			if (res.errors?.length) {
				errorMsg = res.errors.join(' · ');
			}
		} catch (e) {
			errorMsg = e instanceof Error ? e.message : 'Upload failed';
		} finally {
			uploading = false;
			uploadStatus = '';
		}
	}

	function handleFileInput(e: Event, source: 'upload' | 'camera') {
		const input = e.currentTarget as HTMLInputElement;
		if (input.files?.length) {
			uploadFiles(input.files, source);
			input.value = '';
		}
	}

	function handleDrop(e: DragEvent) {
		e.preventDefault();
		dragActive = false;
		if (e.dataTransfer?.files?.length) {
			uploadFiles(e.dataTransfer.files, 'upload');
		}
	}

	// --- Shared Album URL Importer ---
	async function previewAlbum(e: Event) {
		e.preventDefault();
		if (!albumUrl.trim() || previewingAlbum) return;
		previewingAlbum = true;
		errorMsg = '';
		okMsg = '';
		albumPhotos = [];
		try {
			const res = await apiFetch<{ photos: SharedAlbumPhoto[] }>('/api/import/shared-album/preview', {
				method: 'POST',
				body: JSON.stringify({ url: albumUrl.trim() })
			});
			albumPhotos = res.photos ?? [];
			selectedAlbumUrls = new Set(albumPhotos.map((p) => p.base_url));
			if (albumPhotos.length === 0) {
				errorMsg = 'No photos found in that link. Make sure link sharing is turned on for the album.';
			}
		} catch (err) {
			errorMsg = err instanceof Error ? err.message : 'Could not load shared album';
		} finally {
			previewingAlbum = false;
		}
	}

	function toggleAlbumSelection(baseUrl: string) {
		const next = new Set(selectedAlbumUrls);
		if (next.has(baseUrl)) next.delete(baseUrl);
		else next.add(baseUrl);
		selectedAlbumUrls = next;
	}

	async function importSelectedAlbumPhotos() {
		const urls = Array.from(selectedAlbumUrls);
		if (urls.length === 0 || importingAlbum) return;
		importingAlbum = true;
		errorMsg = '';
		okMsg = '';
		try {
			const res = await apiFetch<{ items: WardrobeItem[]; errors?: string[] }>(
				'/api/import/shared-album/import',
				{
					method: 'POST',
					body: JSON.stringify({ urls })
				}
			);
			recentItems = [...(res.items ?? []), ...recentItems];
			okMsg = `Imported ${res.items.length} pieces from shared album with Instant Cutout & AI tags!`;
			albumPhotos = [];
			selectedAlbumUrls = new Set();
			albumUrl = '';
		} catch (err) {
			errorMsg = err instanceof Error ? err.message : 'Shared album import failed';
		} finally {
			importingAlbum = false;
		}
	}
</script>

<div class="page-header">
	<div>
		<h1 class="page-title">Import Pieces</h1>
		<p class="page-subtitle">
			Every photo gets an automatic <strong>Instant Cutout</strong> + <strong>Gemini Vision auto-tag</strong>, with 1-tap <strong>Studio Polish</strong> &amp; <strong>Virtual Try-On</strong>.
		</p>
	</div>
	<div class="row">
		<a class="btn btn-soft btn-sm" href="/routines">⚡ Auto-Sync Routines</a>
		<a class="btn btn-sm" href="/">View Closet →</a>
	</div>
</div>

<div class="card sync-callout" style="margin-bottom:.9rem;">
	<div class="row">
		<div style="flex:1; min-width:220px;">
			<strong>Want hands-free syncing?</strong>
			<p class="muted" style="margin:.18rem 0 0; font-size:.86rem;">
				Paste your Google Photos Closet album link into your <strong>Personal Space</strong> tile once — then your
				<strong>AI Sync Routine</strong> automatically adds new clothes, runs Studio Polish, and archives removed photos!
			</p>
		</div>
		<a class="btn btn-primary btn-sm" href="/space">Open Personal Space →</a>
	</div>
</div>

{#if errorMsg}<div class="error-banner" style="margin-bottom:.85rem;">{errorMsg}</div>{/if}
{#if okMsg}<div class="ok-banner" style="margin-bottom:.85rem;">{okMsg}</div>{/if}
{#if uploadStatus}<div class="card" style="margin-bottom:.85rem; text-align:center;">✨ {uploadStatus}</div>{/if}

<div class="ingest-grid">
	<!-- Path 1: Camera, Paste, Multi-File Upload & PWA Share Target -->
	<section class="card">
		<div class="row" style="margin-bottom:.4rem;">
			<h2 style="margin:0; font-size:1.08rem;">1. Camera, Paste &amp; Photo Upload</h2>
			<span class="pill pill-accent">Instant · Ctrl/Cmd+V</span>
		</div>
		<p class="muted" style="margin:0 0 .85rem; font-size:.87rem;">
			Snap from your phone camera, paste a screenshot (<code>Ctrl+V</code> / <code>⌘V</code>), drag-and-drop multiple photos, or share photos directly from your phone's Share Sheet!
		</p>

		<div
			class="dropzone"
			class:active={dragActive}
			role="region"
			aria-label="Drop wardrobe photos here"
			ondragover={(e) => {
				e.preventDefault();
				dragActive = true;
			}}
			ondragleave={() => (dragActive = false)}
			ondrop={handleDrop}
		>
			<p style="margin:0 0 .75rem; font-weight:600;">Drop or paste clothing photos anywhere on this page</p>
			<div class="row" style="justify-content:center;">
				<label class="btn btn-primary btn-sm">
					📷 Snap Photo
					<input
						type="file"
						accept="image/*"
						capture="environment"
						hidden
						onchange={(e) => handleFileInput(e, 'camera')}
					/>
				</label>
				<label class="btn btn-sm">
					🖼 Choose Photos
					<input
						type="file"
						accept="image/*"
						multiple
						hidden
						onchange={(e) => handleFileInput(e, 'upload')}
					/>
				</label>
			</div>
		</div>
	</section>

	<!-- Path 2: Zero-Auth Google Photos Shared Album URL -->
	<section class="card">
		<div class="row" style="margin-bottom:.4rem;">
			<h2 style="margin:0; font-size:1.08rem;">2. Google Photos Shared Album Link</h2>
			<span class="pill pill-ok">Zero Auth</span>
		</div>
		<p class="muted" style="margin:0 0 .85rem; font-size:.87rem;">
			Turn on link sharing on a Google Photos album and paste the <code>photos.app.goo.gl/...</code> link below for a one-time pick &amp; import — or save it in your <strong>Closet Clothes</strong> tile for automatic Routine syncing.
		</p>

		<form class="row" onsubmit={previewAlbum}>
			<input
				class="input"
				style="flex:1 1 200px;"
				type="url"
				bind:value={albumUrl}
				placeholder="https://photos.app.goo.gl/..."
				required
			/>
			<button type="submit" class="btn btn-primary btn-sm" disabled={previewingAlbum}>
				{previewingAlbum ? 'Loading...' : 'Preview Album'}
			</button>
		</form>

		{#if albumPhotos.length > 0}
			<div class="album-preview">
				<div class="row" style="margin:.75rem 0 .5rem;">
					<strong style="font-size:.88rem;">
						Found {albumPhotos.length} photos ({selectedAlbumUrls.size} selected)
					</strong>
					<div class="spacer"></div>
					<button
						type="button"
						class="btn btn-sm"
						onclick={() => (selectedAlbumUrls = new Set(albumPhotos.map((p) => p.base_url)))}
					>
						Select All
					</button>
					<button
						type="button"
						class="btn btn-sm"
						onclick={() => (selectedAlbumUrls = new Set())}
					>
						Clear
					</button>
					<button
						type="button"
						class="btn btn-primary btn-sm"
						disabled={importingAlbum || selectedAlbumUrls.size === 0}
						onclick={importSelectedAlbumPhotos}
					>
						{importingAlbum ? 'Importing...' : `Import ${selectedAlbumUrls.size}`}
					</button>
				</div>

				<div class="thumb-select-grid">
					{#each albumPhotos as p (p.id)}
						{@const isSel = selectedAlbumUrls.has(p.base_url)}
						<button
							type="button"
							class="thumb-pick"
							class:selected={isSel}
							onclick={() => toggleAlbumSelection(p.base_url)}
						>
							<img src={p.preview_url} alt="Album photo" loading="lazy" />
							<span class="pick-check">{isSel ? '✓' : ''}</span>
						</button>
					{/each}
				</div>
			</div>
		{/if}
	</section>
</div>

{#if recentItems.length > 0}
	<section style="margin-top:1.25rem;">
		<h2 style="margin:0 0 .65rem; font-size:1.1rem;">Just Imported ({recentItems.length})</h2>
		<p class="muted" style="margin:0 0 .75rem; font-size:.86rem;">
			Tap any piece to edit AI tags, run ✨ <strong>Studio Polish</strong>, or try it on.
		</p>
		<div class="recent-grid">
			{#each recentItems as it (it.id)}
				<button type="button" class="recent-card" onclick={() => (inspectItem = it)}>
					<div class="studio-frame recent-img">
						<img src={it.active_image_url} alt={it.title} />
					</div>
					<div class="recent-meta">
						<strong>{it.title}</strong>
						<span class="muted">{it.garment_slot} · {(it.colors || []).join(', ')}</span>
					</div>
				</button>
			{/each}
		</div>
	</section>
{/if}

<ItemDetailModal
	item={inspectItem}
	onClose={() => (inspectItem = null)}
	onUpdated={(u) => (recentItems = recentItems.map((x) => (x.id === u.id ? u : x)))}
	onDeleted={(id) => (recentItems = recentItems.filter((x) => x.id !== id))}
/>

<style>
	.sync-callout {
		background: var(--accent-soft);
		border-color: color-mix(in oklab, var(--accent) 28%, transparent);
	}
	.ingest-grid {
		display: grid;
		grid-template-columns: 1fr;
		gap: 0.9rem;
	}
	.dropzone {
		border: 2px dashed var(--border);
		border-radius: var(--r-lg);
		padding: 1.6rem 1rem;
		text-align: center;
		background: var(--surface-subtle);
		transition: all var(--dur-fast) var(--ease-out);
	}
	.dropzone.active {
		border-color: var(--accent);
		background: var(--accent-soft);
	}
	.thumb-select-grid {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(88px, 1fr));
		gap: 0.45rem;
		max-height: 320px;
		overflow-y: auto;
	}
	.thumb-pick {
		position: relative;
		aspect-ratio: 1;
		border-radius: var(--r-md);
		border: 2px solid transparent;
		padding: 0;
		overflow: hidden;
		cursor: pointer;
		background: var(--surface-subtle);
	}
	.thumb-pick.selected {
		border-color: var(--accent);
	}
	.thumb-pick img {
		width: 100%;
		height: 100%;
		object-fit: cover;
	}
	.pick-check {
		position: absolute;
		top: 5px;
		right: 5px;
		width: 22px;
		height: 22px;
		border-radius: 999px;
		background: var(--accent);
		color: #fff;
		font-size: 0.78rem;
		font-weight: 800;
		display: grid;
		place-items: center;
		opacity: 0;
	}
	.thumb-pick.selected .pick-check {
		opacity: 1;
	}
	.recent-grid {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(160px, 1fr));
		gap: 0.75rem;
	}
	.recent-card {
		border: 1px solid var(--border-subtle);
		border-radius: var(--r-lg);
		background: var(--surface);
		overflow: hidden;
		padding: 0;
		text-align: left;
		cursor: pointer;
	}
	.recent-img {
		aspect-ratio: 4 / 5;
		padding: 0.5rem;
	}
	.recent-img img {
		width: 100%;
		height: 100%;
		object-fit: contain;
	}
	.recent-meta {
		padding: 0.55rem 0.65rem;
		display: flex;
		flex-direction: column;
		gap: 0.15rem;
		font-size: 0.82rem;
	}
</style>
