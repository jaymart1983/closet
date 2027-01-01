<script lang="ts">
	import {
		apiFetch,
		CATEGORIES,
		GARMENT_SLOTS,
		type GarmentSlot,
		type WardrobeCategory,
		type WardrobeItem
	} from '$lib/api';

	interface Props {
		item: WardrobeItem | null;
		enableLaundryTracking?: boolean;
		onClose: () => void;
		onUpdated: (item: WardrobeItem) => void;
		onDeleted: (id: string) => void;
	}

	let {
		item,
		enableLaundryTracking = false,
		onClose,
		onUpdated,
		onDeleted
	}: Props = $props();

	let dlg = $state<HTMLDialogElement | null>(null);
	let saving = $state(false);
	let polishing = $state(false);
	let reanalyzing = $state(false);
	let errorMsg = $state('');
	let okMsg = $state('');

	let title = $state('');
	let category = $state<WardrobeCategory>('other');
	let garmentSlot = $state<GarmentSlot>('upper');
	let subcategory = $state('');
	let colorsText = $state('');
	let pattern = $state('');
	let fabricWeight = $state<'light' | 'medium' | 'heavy'>('medium');
	let formality = $state<'casual' | 'smart_casual' | 'business' | 'formal' | 'active'>('casual');
	let seasons = $state<string[]>([]);
	let tagsText = $state('');
	let notes = $state('');

	const ALL_SEASONS = ['spring', 'summer', 'fall', 'winter'];

	$effect(() => {
		if (item) {
			title = item.title;
			category = item.category;
			garmentSlot = item.garment_slot || 'upper';
			subcategory = item.subcategory || '';
			colorsText = (item.colors || []).join(', ');
			pattern = item.pattern || 'solid';
			fabricWeight = item.fabric_weight || 'medium';
			formality = item.formality || 'casual';
			seasons = [...(item.seasons || [])];
			tagsText = (item.tags || []).join(', ');
			notes = item.notes || '';
			errorMsg = '';
			okMsg = '';
			if (dlg && !dlg.open) {
				dlg.showModal();
			}
		} else if (dlg?.open) {
			dlg.close();
		}
	});

	function toggleSeason(s: string) {
		if (seasons.includes(s)) {
			seasons = seasons.filter((x) => x !== s);
		} else {
			seasons = [...seasons, s];
		}
	}

	async function switchVariant(variant: 'cutout' | 'polished' | 'original') {
		if (!item) return;
		errorMsg = '';
		try {
			const res = await apiFetch<{ item: WardrobeItem }>(`/api/items/${item.id}`, {
				method: 'PATCH',
				body: JSON.stringify({ active_image_variant: variant })
			});
			onUpdated(res.item);
		} catch (e) {
			errorMsg = e instanceof Error ? e.message : 'Could not switch photo view';
		}
	}

	async function runStudioPolish() {
		if (!item || polishing) return;
		polishing = true;
		errorMsg = '';
		okMsg = '';
		try {
			const res = await apiFetch<{ item: WardrobeItem }>(`/api/items/${item.id}/studio-polish`, {
				method: 'POST'
			});
			onUpdated(res.item);
			okMsg = 'Studio Polish complete! You can toggle between Studio Polish, Cutout, and Original anytime.';
		} catch (e) {
			errorMsg = e instanceof Error ? e.message : 'Studio Polish failed';
		} finally {
			polishing = false;
		}
	}

	async function runReanalyze() {
		if (!item || reanalyzing) return;
		reanalyzing = true;
		errorMsg = '';
		try {
			const res = await apiFetch<{ item: WardrobeItem }>(`/api/items/${item.id}/reanalyze`, {
				method: 'POST'
			});
			onUpdated(res.item);
			okMsg = 'AI tags refreshed.';
		} catch (e) {
			errorMsg = e instanceof Error ? e.message : 'AI re-tagging failed';
		} finally {
			reanalyzing = false;
		}
	}

	async function saveMetadata(e: Event) {
		e.preventDefault();
		if (!item || saving) return;
		saving = true;
		errorMsg = '';
		okMsg = '';
		try {
			const res = await apiFetch<{ item: WardrobeItem }>(`/api/items/${item.id}`, {
				method: 'PATCH',
				body: JSON.stringify({
					title: title.trim(),
					category,
					garment_slot: garmentSlot,
					subcategory: subcategory.trim(),
					colors: colorsText.split(',').map((s) => s.trim()).filter(Boolean),
					pattern: pattern.trim(),
					fabric_weight: fabricWeight,
					formality,
					seasons,
					tags: tagsText.split(',').map((s) => s.trim()).filter(Boolean),
					notes: notes.trim()
				})
			});
			onUpdated(res.item);
			okMsg = 'Saved changes.';
		} catch (err) {
			errorMsg = err instanceof Error ? err.message : 'Could not save changes';
		} finally {
			saving = false;
		}
	}

	async function toggleQuick(patch: Record<string, unknown>) {
		if (!item) return;
		try {
			const res = await apiFetch<{ item: WardrobeItem }>(`/api/items/${item.id}`, {
				method: 'PATCH',
				body: JSON.stringify(patch)
			});
			onUpdated(res.item);
		} catch (err) {
			errorMsg = err instanceof Error ? err.message : 'Update failed';
		}
	}

	async function handleDelete() {
		if (!item) return;
		if (!confirm(`Remove "${item.title}" from your closet?`)) return;
		try {
			await apiFetch(`/api/items/${item.id}`, { method: 'DELETE' });
			onDeleted(item.id);
			onClose();
		} catch (err) {
			errorMsg = err instanceof Error ? err.message : 'Delete failed';
		}
	}
</script>

<dialog
	bind:this={dlg}
	class="mwap-dlg detail-dialog"
	oncancel={(e) => {
		e.preventDefault();
		onClose();
	}}
>
	{#if item}
		<div class="mwap-dlg-head">
			<div>
				<h2 style="margin:0; font-size:1.1rem;">{item.title}</h2>
				<span class="muted" style="font-size:.82rem; text-transform:capitalize;">
					{item.category}{item.subcategory ? ` · ${item.subcategory}` : ''}
				</span>
			</div>
			<button type="button" class="btn btn-sm" onclick={onClose} aria-label="Close">✕</button>
		</div>

		<div class="mwap-dlg-body detail-body">
			{#if errorMsg}<div class="error-banner" style="margin-bottom:.75rem;">{errorMsg}</div>{/if}
			{#if okMsg}<div class="ok-banner" style="margin-bottom:.75rem;">{okMsg}</div>{/if}

			<div class="detail-grid">
				<div class="photo-col">
					<div class="studio-frame preview-box">
						{#if item.active_image_url}
							<img src={item.active_image_url} alt={item.title} />
						{/if}
					</div>

					<div class="variant-tabs">
						<button
							type="button"
							class="chip"
							class:active={item.active_image_variant === 'cutout'}
							disabled={!item.has_cutout}
							onclick={() => switchVariant('cutout')}
						>
							Cutout
						</button>
						<button
							type="button"
							class="chip"
							class:active={item.active_image_variant === 'polished'}
							disabled={!item.has_polished}
							onclick={() => switchVariant('polished')}
						>
							Studio Polish
						</button>
						<button
							type="button"
							class="chip"
							class:active={item.active_image_variant === 'original'}
							disabled={!item.has_original}
							onclick={() => switchVariant('original')}
						>
							Original
						</button>
					</div>

					<div class="row" style="margin-top:.65rem;">
						<button
							type="button"
							class="btn btn-primary btn-sm"
							style="flex:1;"
							disabled={polishing}
							onclick={runStudioPolish}
						>
							{polishing ? '✨ Polishing flat-lay...' : item.has_polished ? '✨ Re-run Studio Polish' : '✨ Studio Polish'}
						</button>
						<button
							type="button"
							class="btn btn-sm"
							disabled={reanalyzing}
							onclick={runReanalyze}
						>
							{reanalyzing ? 'Tagging...' : 'Re-tag AI'}
						</button>
					</div>

					<div class="row" style="margin-top:.55rem;">
						<a
							class="btn btn-soft btn-sm"
							href={`/try-on?item_id=${encodeURIComponent(item.id)}`}
							onclick={onClose}
						>
							👗 Try On Me
						</a>
						<button
							type="button"
							class="btn btn-sm"
							class:btn-soft={item.favorite}
							onclick={() => toggleQuick({ favorite: !item.favorite })}
						>
							{item.favorite ? '♥ Favorited' : '♡ Favorite'}
						</button>
						{#if enableLaundryTracking}
							<button
								type="button"
								class="btn btn-sm"
								class:btn-soft={item.in_laundry}
								onclick={() => toggleQuick({ in_laundry: !item.in_laundry })}
							>
								{item.in_laundry ? '🧺 In Laundry' : 'Mark Laundry'}
							</button>
							<button
								type="button"
								class="btn btn-sm"
								onclick={() => toggleQuick({ log_worn_now: true })}
							>
								Wore Today ({item.wear_count})
							</button>
						{/if}
					</div>
				</div>

				<form class="meta-form" onsubmit={saveMetadata}>
					<div>
						<label class="label" for="it-title">Title</label>
						<input id="it-title" class="input" bind:value={title} required />
					</div>

					<div class="two-col">
						<div>
							<label class="label" for="it-slot">Try-On Garment Slot</label>
							<select id="it-slot" class="select" bind:value={garmentSlot}>
								{#each GARMENT_SLOTS.filter((s) => s.id !== 'all') as s (s.id)}
									<option value={s.id}>{s.label}</option>
								{/each}
							</select>
						</div>
						<div>
							<label class="label" for="it-cat">Category</label>
							<select id="it-cat" class="select" bind:value={category}>
								{#each CATEGORIES.filter((c) => c.id !== 'all') as c (c.id)}
									<option value={c.id}>{c.label}</option>
								{/each}
							</select>
						</div>
					</div>

					<div>
						<label class="label" for="it-sub">Subcategory</label>
						<input id="it-sub" class="input" bind:value={subcategory} placeholder="e.g. cashmere sweater" />
					</div>

					<div class="two-col">
						<div>
							<label class="label" for="it-weight">Fabric Weight</label>
							<select id="it-weight" class="select" bind:value={fabricWeight}>
								<option value="light">Light</option>
								<option value="medium">Medium</option>
								<option value="heavy">Heavy</option>
							</select>
						</div>
						<div>
							<label class="label" for="it-form">Formality</label>
							<select id="it-form" class="select" bind:value={formality}>
								<option value="casual">Casual</option>
								<option value="smart_casual">Smart Casual</option>
								<option value="business">Business</option>
								<option value="formal">Formal</option>
								<option value="active">Active</option>
							</select>
						</div>
					</div>

					<div class="two-col">
						<div>
							<label class="label" for="it-colors">Colors (comma separated)</label>
							<input id="it-colors" class="input" bind:value={colorsText} placeholder="cream, camel" />
						</div>
						<div>
							<label class="label" for="it-pattern">Pattern</label>
							<input id="it-pattern" class="input" bind:value={pattern} placeholder="solid, striped..." />
						</div>
					</div>

					<div>
						<span class="label">Seasons</span>
						<div class="row">
							{#each ALL_SEASONS as s (s)}
								<button
									type="button"
									class="chip"
									class:active={seasons.includes(s)}
									onclick={() => toggleSeason(s)}
								>
									{s}
								</button>
							{/each}
						</div>
					</div>

					<div>
						<label class="label" for="it-tags">Style Tags</label>
						<input id="it-tags" class="input" bind:value={tagsText} placeholder="cozy, layering, neutral" />
					</div>

					<div>
						<label class="label" for="it-notes">Notes</label>
						<textarea id="it-notes" class="textarea" rows="2" bind:value={notes}></textarea>
					</div>

					<div class="row" style="margin-top:.25rem;">
						<button type="submit" class="btn btn-primary btn-sm" disabled={saving}>
							{saving ? 'Saving...' : 'Save Changes'}
						</button>
						<div class="spacer"></div>
						<button type="button" class="btn btn-danger btn-sm" onclick={handleDelete}>
							Delete Item
						</button>
					</div>
				</form>
			</div>
		</div>
	{/if}
</dialog>

<style>
	.detail-dialog {
		width: min(860px, calc(100vw - 24px));
		max-height: calc(100dvh - 28px);
	}
	.detail-body {
		max-height: calc(100dvh - 115px);
	}
	.detail-grid {
		display: grid;
		grid-template-columns: 1fr;
		gap: 1.15rem;
	}
	@media (min-width: 720px) {
		.detail-grid {
			grid-template-columns: 300px minmax(0, 1fr);
		}
	}
	.preview-box {
		aspect-ratio: 4 / 5;
		border-radius: var(--r-lg);
		border: 1px solid var(--border-subtle);
		padding: 0.75rem;
	}
	.preview-box img {
		width: 100%;
		height: 100%;
		object-fit: contain;
	}
	.variant-tabs {
		display: flex;
		gap: 0.4rem;
		justify-content: center;
		margin-top: 0.65rem;
		flex-wrap: wrap;
	}
	.meta-form {
		display: flex;
		flex-direction: column;
		gap: 0.65rem;
		min-width: 0;
	}
	.two-col {
		display: grid;
		grid-template-columns: 1fr 1fr;
		gap: 0.6rem;
	}
</style>
