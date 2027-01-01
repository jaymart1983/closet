<script lang="ts">
	import { onMount } from 'svelte';
	import { AiChatComposer } from '@mwap/ui';
	import {
		AI_COMPOSER_MODELS,
		apiFetch,
		type AIRoutine,
		type RoutineRun,
		type RoutineSchedule,
		type RoutineType,
		type SpaceTile
	} from '$lib/api';

	let routines = $state<AIRoutine[]>([]);
	let tiles = $state<SpaceTile[]>([]);
	let runsByRoutine = $state<Record<string, RoutineRun[]>>({});
	let expandedLogs = $state<Record<string, boolean>>({});

	let loading = $state(true);
	let runningId = $state<string | null>(null);
	let savingId = $state<string | null>(null);
	let creatingRoutine = $state(false);
	let composerText = $state('');
	let selectedModel = $state('gemini-2.5-flash');
	let errorMsg = $state('');
	let okMsg = $state('');

	async function loadAll() {
		loading = true;
		errorMsg = '';
		try {
			const [rtRes, tileRes] = await Promise.all([
				apiFetch<{ routines: AIRoutine[] }>('/api/routines'),
				apiFetch<{ tiles: SpaceTile[] }>('/api/space/tiles')
			]);
			routines = rtRes.routines ?? [];
			tiles = tileRes.tiles ?? [];
		} catch (e) {
			errorMsg = e instanceof Error ? e.message : 'Failed to load AI Routines';
		} finally {
			loading = false;
		}
	}

	onMount(loadAll);

	function showToast(msg: string) {
		okMsg = msg;
		setTimeout(() => {
			if (okMsg === msg) okMsg = '';
		}, 3800);
	}

	function toggleLinkedTile(rt: AIRoutine, tileId: string) {
		const has = rt.linked_tile_ids.includes(tileId);
		const nextIds = has
			? rt.linked_tile_ids.filter((id) => id !== tileId)
			: [...rt.linked_tile_ids, tileId];
		const updated = { ...rt, linked_tile_ids: nextIds };
		routines = routines.map((r) => (r.id === rt.id ? updated : r));
		saveRoutine(updated);
	}

	async function saveRoutine(rt: AIRoutine) {
		savingId = rt.id;
		errorMsg = '';
		try {
			const res = await apiFetch<{ routine: AIRoutine }>(`/api/routines/${rt.id}`, {
				method: 'PATCH',
				body: JSON.stringify({
					name: rt.name,
					description: rt.description,
					routine_type: rt.routine_type,
					linked_tile_ids: rt.linked_tile_ids,
					instructions: rt.instructions,
					schedule: rt.schedule,
					enabled: rt.enabled,
					auto_polish: rt.auto_polish,
					sync_removals: rt.sync_removals
				})
			});
			routines = routines.map((r) => (r.id === res.routine.id ? res.routine : r));
			showToast(`Saved "${res.routine.name}".`);
		} catch (e) {
			errorMsg = e instanceof Error ? e.message : 'Could not save routine';
		} finally {
			savingId = null;
		}
	}

	async function runNow(rt: AIRoutine) {
		if (runningId) return;
		runningId = rt.id;
		errorMsg = '';
		okMsg = '';
		try {
			const res = await apiFetch<{ routine: AIRoutine; run: RoutineRun }>(`/api/routines/${rt.id}/run`, {
				method: 'POST'
			});
			routines = routines.map((r) => (r.id === res.routine.id ? res.routine : r));
			const prev = runsByRoutine[rt.id] ?? [];
			runsByRoutine = { ...runsByRoutine, [rt.id]: [res.run, ...prev.filter((x) => x.id !== res.run.id)] };
			expandedLogs = { ...expandedLogs, [rt.id]: true };
			showToast(res.routine.last_summary?.message || `Routine "${rt.name}" completed!`);
		} catch (e) {
			errorMsg = e instanceof Error ? e.message : 'Routine execution failed';
		} finally {
			runningId = null;
		}
	}

	async function toggleRunHistory(routineId: string) {
		const next = !expandedLogs[routineId];
		expandedLogs = { ...expandedLogs, [routineId]: next };
		if (next && !runsByRoutine[routineId]) {
			try {
				const res = await apiFetch<{ runs: RoutineRun[] }>(`/api/routines/${routineId}/runs`);
				runsByRoutine = { ...runsByRoutine, [routineId]: res.runs ?? [] };
			} catch {
				// ignore
			}
		}
	}

	async function deleteRoutine(rt: AIRoutine) {
		if (!confirm(`Delete routine "${rt.name}"?`)) return;
		await apiFetch(`/api/routines/${rt.id}`, { method: 'DELETE' });
		routines = routines.filter((r) => r.id !== rt.id);
		showToast(`Deleted "${rt.name}".`);
	}

	async function createFromComposer(text: string) {
		if (!text.trim() || creatingRoutine) return;
		creatingRoutine = true;
		errorMsg = '';
		try {
			const low = text.toLowerCase();
			let rtype: RoutineType = 'custom';
			let name = text.length > 48 ? text.slice(0, 45) + '...' : text;
			const linkedIds: string[] = [];

			if (low.includes('sync') || low.includes('album') || low.includes('closet') || low.includes('polish')) {
				rtype = 'closet_sync';
				const ct = tiles.find((t) => t.slug === 'closet-clothes');
				if (ct) linkedIds.push(ct.id);
			} else if (low.includes('style') || low.includes('profile') || low.includes('trend')) {
				rtype = 'style_profile';
				const st = tiles.find((t) => t.slug === 'my-style');
				if (st) linkedIds.push(st.id);
			} else if (tiles.length > 0) {
				linkedIds.push(tiles[0].id);
			}

			let schedule: RoutineSchedule = 'manual';
			if (low.includes('daily') || low.includes('every day')) schedule = 'daily';
			else if (low.includes('hourly') || low.includes('every hour')) schedule = 'hourly';
			else if (low.includes('6 hour') || low.includes('6h')) schedule = 'every_6h';

			const res = await apiFetch<{ routine: AIRoutine }>('/api/routines', {
				method: 'POST',
				body: JSON.stringify({
					name,
					routine_type: rtype,
					linked_tile_ids: linkedIds,
					instructions: text.trim(),
					schedule,
					enabled: true,
					auto_polish: true,
					sync_removals: true
				})
			});
			routines = [...routines, res.routine];
			showToast(`Created routine "${res.routine.name}"!`);
		} catch (e) {
			errorMsg = e instanceof Error ? e.message : 'Could not create routine';
		} finally {
			creatingRoutine = false;
		}
	}

	function formatTime(iso?: string | null): string {
		if (!iso) return 'Never';
		try {
			return new Date(iso).toLocaleString();
		} catch {
			return iso;
		}
	}
</script>

<div class="routines-shell">
	<div class="page-header" style="margin-bottom:.85rem;">
		<div>
			<h1 class="page-title">AI Routines</h1>
			<p class="page-subtitle">
				Automations linked to your Personal Space tiles — sync Google Photos albums, auto-polish garments for Virtual Try-On, and archive removed pieces.
			</p>
		</div>
		<a class="btn btn-soft btn-sm" href="/space">Manage Personal Space Tiles →</a>
	</div>

	{#if errorMsg}<div class="error-banner" style="margin-bottom:.85rem;">{errorMsg}</div>{/if}
	{#if okMsg}<div class="ok-banner" style="margin-bottom:.85rem;">{okMsg}</div>{/if}

	<div class="routines-feed">
		{#if loading}
			<div class="card" style="text-align:center; padding:2.5rem;">
				<p class="muted" style="margin:0;">Loading your AI Routines...</p>
			</div>
		{:else}
			{#each routines as rt (rt.id)}
				<article class="card routine-card">
					<div class="row" style="margin-bottom:.55rem;">
						<span class="pill pill-accent">
							{#if rt.routine_type === 'closet_sync'}👗 Closet Sync
							{:else if rt.routine_type === 'style_profile'}✨ Style Profile
							{:else}⚡ Custom AI
							{/if}
						</span>
						<input
							class="routine-name-input"
							bind:value={rt.name}
							onblur={() => saveRoutine(rt)}
						/>
						<label class="toggle-inline">
							<input
								type="checkbox"
								bind:checked={rt.enabled}
								onchange={() => saveRoutine(rt)}
							/>
							<span>{rt.enabled ? 'Enabled' : 'Paused'}</span>
						</label>
					</div>

					<!-- Linked Personal Space Tiles -->
					<div class="field-block">
						<span class="label">Linked Personal Space Tiles</span>
						<div class="row">
							{#each tiles as t (t.id)}
								{@const linked = rt.linked_tile_ids.includes(t.id)}
								<button
									type="button"
									class="chip"
									class:active={linked}
									onclick={() => toggleLinkedTile(rt, t.id)}
								>
									{linked ? '✓ ' : ''}{t.icon} {t.title}
								</button>
							{/each}
						</div>
					</div>

					<!-- Natural-Language AI Instructions -->
					<div class="field-block">
						<label class="label" for={`instr-${rt.id}`}>Plain-English AI Instructions</label>
						<textarea
							id={`instr-${rt.id}`}
							class="textarea"
							rows="2"
							bind:value={rt.instructions}
							onblur={() => saveRoutine(rt)}
							placeholder="Describe what this routine should do with your linked tiles..."
						></textarea>
					</div>

					<!-- Schedule & Sync Options -->
					<div class="options-row">
						<div>
							<label class="label" for={`sched-${rt.id}`}>Schedule</label>
							<select
								id={`sched-${rt.id}`}
								class="select"
								bind:value={rt.schedule}
								onchange={() => saveRoutine(rt)}
							>
								<option value="manual">Manual only</option>
								<option value="hourly">Every hour</option>
								<option value="every_6h">Every 6 hours</option>
								<option value="daily">Daily</option>
							</select>
						</div>

						<div>
							<label class="label" for={`type-${rt.id}`}>Routine Type</label>
							<select
								id={`type-${rt.id}`}
								class="select"
								bind:value={rt.routine_type}
								onchange={() => saveRoutine(rt)}
							>
								<option value="closet_sync">Closet Photo Sync</option>
								<option value="style_profile">Style Profile Analyzer</option>
								<option value="custom">Custom AI Routine</option>
							</select>
						</div>

						{#if rt.routine_type === 'closet_sync'}
							<label class="check-card">
								<input
									type="checkbox"
									bind:checked={rt.auto_polish}
									onchange={() => saveRoutine(rt)}
								/>
								<div>
									<strong>Auto-Polish</strong>
									<small class="muted">Flatten, studio light &amp; prep for Try-On</small>
								</div>
							</label>

							<label class="check-card">
								<input
									type="checkbox"
									bind:checked={rt.sync_removals}
									onchange={() => saveRoutine(rt)}
								/>
								<div>
									<strong>Sync Removals</strong>
									<small class="muted">Archive pieces removed from album/tile</small>
								</div>
							</label>
						{/if}
					</div>

					<!-- Last Run Summary -->
					{#if rt.last_summary}
						<div class="summary-box">
							<div class="row" style="margin-bottom:.25rem;">
								<span class="pill" class:pill-ok={rt.last_status === 'completed'} class:pill-warn={rt.last_status === 'failed'}>
									Last run: {rt.last_status || 'done'} · {formatTime(rt.last_run_at)}
								</span>
								{#if rt.routine_type === 'closet_sync'}
									<span class="pill">+{rt.last_summary.added_count} added</span>
									<span class="pill">✨ {rt.last_summary.updated_count} polished</span>
									<span class="pill">−{rt.last_summary.removed_count} archived</span>
								{/if}
							</div>
							<p style="margin:.2rem 0 0; font-size:.86rem;">{rt.last_summary.message}</p>
							{#if rt.last_summary.highlights?.length}
								<ul class="highlights-list">
									{#each rt.last_summary.highlights as hl, i (i)}
										<li>{hl}</li>
									{/each}
								</ul>
							{/if}
						</div>
					{/if}

					<!-- Action Buttons -->
					<div class="row" style="margin-top:.75rem;">
						<button
							type="button"
							class="btn btn-primary btn-sm"
							disabled={runningId !== null}
							onclick={() => runNow(rt)}
						>
							{runningId === rt.id ? '⏳ Running Routine...' : '▶ Run Now'}
						</button>
						<button
							type="button"
							class="btn btn-sm"
							disabled={savingId === rt.id}
							onclick={() => saveRoutine(rt)}
						>
							{savingId === rt.id ? 'Saving...' : 'Save'}
						</button>
						<button
							type="button"
							class="btn btn-sm"
							onclick={() => toggleRunHistory(rt.id)}
						>
							{expandedLogs[rt.id] ? 'Hide Logs' : 'Run History'}
						</button>
						<div class="spacer"></div>
						<button
							type="button"
							class="btn btn-danger btn-sm"
							onclick={() => deleteRoutine(rt)}
						>
							Delete
						</button>
					</div>

					<!-- Expandable Run History Logs -->
					{#if expandedLogs[rt.id]}
						<div class="logs-drawer">
							{#if !runsByRoutine[rt.id]}
								<p class="muted" style="margin:0; font-size:.82rem;">Loading run history...</p>
							{:else if runsByRoutine[rt.id].length === 0}
								<p class="muted" style="margin:0; font-size:.82rem;">No runs recorded yet. Click "▶ Run Now" above!</p>
							{:else}
								{#each runsByRoutine[rt.id] as run (run.id)}
									<div class="run-row">
										<div class="row" style="margin-bottom:.3rem;">
											<strong style="font-size:.82rem;">{formatTime(run.started_at)}</strong>
											<span class="pill" class:pill-ok={run.status === 'completed'} class:pill-warn={run.status === 'failed'}>
												{run.status}
											</span>
											<span class="muted" style="font-size:.76rem;">
												+{run.added_count} / ~{run.updated_count} / −{run.removed_count}
											</span>
										</div>
										{#if run.error_message}
											<div style="color:var(--danger); font-size:.8rem; margin-bottom:.25rem;">
												{run.error_message}
											</div>
										{/if}
										<div class="log-lines">
											{#each run.log_entries as entry, idx (idx)}
												<div class="log-line" class:ok={entry.level === 'ok'} class:warn={entry.level === 'warn'} class:err={entry.level === 'error'}>
													<span>{entry.message}</span>
												</div>
											{/each}
										</div>
									</div>
								{/each}
							{/if}
						</div>
					{/if}
				</article>
			{/each}
		{/if}
	</div>

	<div class="composer-dock">
		<AiChatComposer
			bind:value={composerText}
			bind:selectedModel={selectedModel}
			models={AI_COMPOSER_MODELS}
			loading={creatingRoutine}
			allowAttachments={false}
			placeholder="Create a new AI Routine in plain English... (e.g. Daily sync my Closet Clothes tile & polish new items for Try-On)"
			onSend={({ text }) => createFromComposer(text)}
		/>
	</div>
</div>

<style>
	.routines-shell {
		display: flex;
		flex-direction: column;
		min-height: calc(100dvh - 115px);
	}
	.routines-feed {
		flex: 1;
		display: flex;
		flex-direction: column;
		gap: 0.95rem;
		padding-bottom: 1.25rem;
	}
	.routine-card {
		padding: 1.05rem;
	}
	.routine-name-input {
		flex: 1 1 200px;
		min-width: 0;
		border: 1px solid transparent;
		background: transparent;
		font-size: 1.06rem;
		font-weight: 700;
		color: var(--text);
		padding: 0.2rem 0.45rem;
		border-radius: 8px;
	}
	.routine-name-input:focus {
		border-color: var(--accent);
		background: var(--surface-raised);
		outline: none;
	}
	.toggle-inline {
		display: inline-flex;
		align-items: center;
		gap: 0.35rem;
		font-size: 0.84rem;
		font-weight: 600;
		cursor: pointer;
	}
	.toggle-inline input {
		width: 17px;
		height: 17px;
		accent-color: var(--accent);
	}
	.field-block {
		margin-top: 0.65rem;
	}
	.options-row {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(175px, 1fr));
		gap: 0.65rem;
		margin-top: 0.7rem;
		align-items: end;
	}
	.check-card {
		display: flex;
		align-items: flex-start;
		gap: 0.5rem;
		padding: 0.55rem 0.7rem;
		border-radius: var(--r-md);
		border: 1px solid var(--border-subtle);
		background: var(--surface-subtle);
		cursor: pointer;
		font-size: 0.84rem;
	}
	.check-card input {
		width: 17px;
		height: 17px;
		margin-top: 2px;
		accent-color: var(--accent);
		flex-shrink: 0;
	}
	.check-card small {
		display: block;
		font-size: 0.74rem;
	}
	.summary-box {
		margin-top: 0.75rem;
		padding: 0.7rem 0.85rem;
		border-radius: var(--r-md);
		background: var(--surface-subtle);
		border: 1px solid var(--border-subtle);
	}
	.highlights-list {
		margin: 0.4rem 0 0;
		padding-left: 1.15rem;
		font-size: 0.83rem;
		color: var(--text-muted);
	}
	.logs-drawer {
		margin-top: 0.75rem;
		padding-top: 0.75rem;
		border-top: 1px solid var(--border-subtle);
		display: flex;
		flex-direction: column;
		gap: 0.6rem;
	}
	.run-row {
		padding: 0.6rem 0.75rem;
		border-radius: var(--r-md);
		background: var(--code-bg);
		border: 1px solid var(--border-subtle);
	}
	.log-lines {
		display: flex;
		flex-direction: column;
		gap: 0.2rem;
		font-size: 0.78rem;
		font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
	}
	.log-line.ok {
		color: var(--ok);
	}
	.log-line.warn {
		color: var(--warn);
	}
	.log-line.err {
		color: var(--danger);
	}
	.composer-dock {
		position: sticky;
		bottom: calc(0.6rem + var(--safe-bottom));
		z-index: 15;
		padding-top: 0.4rem;
	}
</style>
