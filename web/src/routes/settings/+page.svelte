<script lang="ts">
	import { onMount } from 'svelte';
	import { ProfileSettingsPanel, type ProfileSettingsTab } from '@mwap/ui';
	import {
		apiFetch,
		fetchAuthState,
		weatherEmoji,
		type AuthState,
		type AuthUser,
		type StylistPreferences,
		type WeatherSnapshot
	} from '$lib/api';
	import { ACCENT_PRESETS, closetTheme } from '$lib/theme.svelte';

	interface PatRow {
		id: string;
		name: string;
		display_prefix: string;
		scopes: string[];
		last_used_at?: string | null;
		created_at: string;
	}

	interface OAuthClientRow {
		client_id: string;
		client_name: string;
		registration_mode: string;
		approved_at?: string | null;
		last_used_at?: string | null;
		created_at: string;
	}

	let auth = $state<AuthState | null>(null);
	let prefs = $state<StylistPreferences | null>(null);
	let liveWeather = $state<WeatherSnapshot | null>(null);
	let savingPrefs = $state(false);
	let newRuleLabel = $state('');
	let newRuleDesc = $state('');

	let mcpUrl = $state('');
	let pats = $state<PatRow[]>([]);
	let clients = $state<OAuthClientRow[]>([]);
	let patName = $state('');
	let patWrite = $state(true);
	let newlyMintedPat = $state('');

	let errorMsg = $state('');
	let okMsg = $state('');

	async function load() {
		try {
			const [me, prefsRes, mcpRes] = await Promise.all([
				fetchAuthState(),
				apiFetch<{ preferences: StylistPreferences }>('/api/preferences'),
				apiFetch<{ mcp_url: string; clients: OAuthClientRow[]; pats: PatRow[] }>('/api/settings/mcp')
			]);
			auth = me;
			prefs = prefsRes.preferences;
			mcpUrl = mcpRes.mcp_url;
			clients = mcpRes.clients ?? [];
			pats = mcpRes.pats ?? [];

			if (prefs?.home_location) {
				apiFetch<{ weather: WeatherSnapshot | null }>('/api/weather')
					.then((w) => (liveWeather = w.weather))
					.catch(() => {});
			}
		} catch (e) {
			errorMsg = e instanceof Error ? e.message : 'Failed to load settings';
		}
	}

	onMount(load);

	async function saveStylistPrefs(e?: Event) {
		e?.preventDefault();
		if (!prefs || savingPrefs) return;
		savingPrefs = true;
		errorMsg = '';
		okMsg = '';
		try {
			const res = await apiFetch<{ preferences: StylistPreferences }>('/api/preferences', {
				method: 'PUT',
				body: JSON.stringify(prefs)
			});
			prefs = res.preferences;
			okMsg = 'Stylist preferences & weather settings saved!';
			if (prefs.home_location) {
				const w = await apiFetch<{ weather: WeatherSnapshot | null }>('/api/weather').catch(() => ({
					weather: null
				}));
				liveWeather = w.weather;
			} else {
				liveWeather = null;
			}
		} catch (err) {
			errorMsg = err instanceof Error ? err.message : 'Could not save preferences';
		} finally {
			savingPrefs = false;
		}
	}

	function addCustomConsideration() {
		if (!prefs || !newRuleLabel.trim()) return;
		const id = 'custom_' + Date.now();
		prefs = {
			...prefs,
			considerations: [
				...prefs.considerations,
				{
					id,
					label: newRuleLabel.trim(),
					description: newRuleDesc.trim() || 'Personal styling consideration',
					enabled: true
				}
			]
		};
		newRuleLabel = '';
		newRuleDesc = '';
	}

	function removeConsideration(id: string) {
		if (!prefs) return;
		prefs = {
			...prefs,
			considerations: prefs.considerations.filter((c) => c.id !== id)
		};
	}

	async function createPat(e: Event) {
		e.preventDefault();
		errorMsg = '';
		newlyMintedPat = '';
		try {
			const res = await apiFetch<{ token: string }>('/api/settings/mcp/pats', {
				method: 'POST',
				body: JSON.stringify({ name: patName.trim(), scopes: patWrite ? ['read', 'write'] : ['read'] })
			});
			newlyMintedPat = res.token;
			patName = '';
			await load();
		} catch (err) {
			errorMsg = err instanceof Error ? err.message : 'Could not create token';
		}
	}

	async function revokePat(id: string) {
		await apiFetch(`/api/settings/mcp/pats/${encodeURIComponent(id)}`, { method: 'DELETE' });
		okMsg = 'Token revoked.';
		await load();
	}

	async function revokeClient(clientId: string) {
		await apiFetch(`/api/settings/mcp/clients/${encodeURIComponent(clientId)}`, { method: 'DELETE' });
		okMsg = 'Disconnected AI client.';
		await load();
	}

	function handleProfileUpdated(updated: AuthUser) {
		if (auth) auth = { ...auth, user: updated };
		if (typeof window !== 'undefined') {
			window.dispatchEvent(new CustomEvent<AuthUser>('closet:auth-updated', { detail: updated }));
		}
	}

	async function logout(all: boolean) {
		await apiFetch(all ? '/auth/logout-all' : '/auth/logout', { method: 'POST' });
		window.location.assign('/');
	}

	async function copyText(val: string, label: string) {
		await navigator.clipboard.writeText(val);
		okMsg = `Copied ${label}.`;
	}

	const extraTabs = $derived<ProfileSettingsTab[]>([
		{
			id: 'stylist',
			label: 'Stylist & Weather',
			icon: 'bell',
			content: stylistTab
		},
		{
			id: 'appearance',
			label: 'Appearance',
			icon: 'palette',
			content: appearanceTab
		},
		{
			id: 'mcp',
			label: 'Connected AI / MCP',
			icon: 'plug',
			content: mcpTab
		}
	]);
</script>

{#snippet stylistTab()}
	<section class="settings-section">
		{#if errorMsg}<div class="error-banner">{errorMsg}</div>{/if}
		{#if okMsg}<div class="ok-banner">{okMsg}</div>{/if}

		{#if prefs}
			<form class="card stack" onsubmit={saveStylistPrefs}>
				<h2 style="margin:0; font-size:1.08rem;">Live Local Weather</h2>
				<div class="two-col">
					<div>
						<label class="label" for="pref-loc">Home City or ZIP Code</label>
						<input
							id="pref-loc"
							class="input"
							bind:value={prefs.home_location}
							placeholder="e.g. Austin, TX or 78701"
						/>
					</div>
					<div>
						<label class="label" for="pref-unit">Temperature Unit</label>
						<select id="pref-unit" class="select" bind:value={prefs.temp_unit}>
							<option value="F">Fahrenheit (°F)</option>
							<option value="C">Celsius (°C)</option>
						</select>
					</div>
				</div>

				{#if liveWeather}
					<div class="pill pill-accent" style="align-self:flex-start;">
						{weatherEmoji(liveWeather.icon)} {liveWeather.summary}
					</div>
				{/if}

				<hr class="divider" />

				<div class="row" style="justify-content:space-between;">
					<div>
						<strong>Optional Laundry &amp; Wear Tracking</strong>
						<p class="muted" style="margin:.15rem 0 0; font-size:.84rem;">
							Off by default so Closet stays effortless. Turn on to track "In Laundry" status and "Wearing Today" counts.
						</p>
					</div>
					<input
						type="checkbox"
						style="width:20px; height:20px; accent-color:var(--accent);"
						bind:checked={prefs.enable_laundry_tracking}
					/>
				</div>

				<hr class="divider" />

				<h2 style="margin:0; font-size:1.05rem;">Standing Stylist Considerations</h2>
				<div class="stack" style="gap:.5rem;">
					{#each prefs.considerations as c (c.id)}
						<label class="consid-row">
							<input
								type="checkbox"
								style="width:18px; height:18px; accent-color:var(--accent);"
								bind:checked={c.enabled}
							/>
							<div style="flex:1;">
								<strong style="font-size:.9rem;">{c.label}</strong>
								<div class="muted" style="font-size:.8rem;">{c.description}</div>
							</div>
							{#if c.id.startsWith('custom_')}
								<button type="button" class="btn btn-sm" onclick={() => removeConsideration(c.id)}>
									×
								</button>
							{/if}
						</label>
					{/each}
				</div>

				<div class="row" style="margin-top:.35rem;">
					<input
						class="input"
						style="flex:1 1 160px;"
						bind:value={newRuleLabel}
						placeholder="Add custom consideration (e.g. Always keep shoulders warm)"
					/>
					<input
						class="input"
						style="flex:1 1 180px;"
						bind:value={newRuleDesc}
						placeholder="Short description..."
					/>
					<button type="button" class="btn btn-sm" onclick={addCustomConsideration}>+ Add</button>
				</div>

				<div style="margin-top:.4rem;">
					<label class="label" for="pref-rules">Custom Style Notes &amp; Preferences</label>
					<textarea
						id="pref-rules"
						class="textarea"
						rows="3"
						bind:value={prefs.custom_style_rules}
						placeholder="e.g. I love warm earth tones and relaxed tailoring, prefer comfy sneakers or low block heels on weekdays, and always get cold in restaurants."
					></textarea>
				</div>

				<div class="row">
					<button type="submit" class="btn btn-primary" disabled={savingPrefs}>
						{savingPrefs ? 'Saving...' : 'Save Stylist Settings'}
					</button>
				</div>
			</form>
		{/if}
	</section>
{/snippet}

{#snippet appearanceTab()}
	<section class="settings-section">
		<div class="card stack">
			<h2 style="margin:0; font-size:1.08rem;">Theme</h2>
			<div class="row">
				<button
					type="button"
					class="chip"
					class:active={closetTheme.mode === 'warm-parchment'}
					onclick={() => closetTheme.setMode('warm-parchment')}
				>
					☀️ Warm Parchment (Default)
				</button>
				<button
					type="button"
					class="chip"
					class:active={closetTheme.mode === 'dark'}
					onclick={() => closetTheme.setMode('dark')}
				>
					🌙 Evening Dark
				</button>
			</div>

			<h3 style="margin:.5rem 0 0; font-size:.96rem;">Accent Color</h3>
			<div class="row">
				{#each ACCENT_PRESETS as p (p.id)}
					<button
						type="button"
						class="chip"
						class:active={closetTheme.accent === p.id}
						onclick={() => closetTheme.setAccent(p.id)}
					>
						<span class="swatch" style="background:{p.light}"></span>
						{p.label}
					</button>
				{/each}
			</div>
		</div>
	</section>
{/snippet}

{#snippet mcpTab()}
	<section class="settings-section">
		{#if errorMsg}<div class="error-banner">{errorMsg}</div>{/if}
		{#if okMsg}<div class="ok-banner">{okMsg}</div>{/if}

		<div class="card stack">
			<div class="row">
				<h2 style="margin:0; font-size:1.05rem;">1-Click MCP Connection</h2>
				<span class="pill pill-accent">OAuth 2.1</span>
			</div>
			<p class="muted" style="margin:0; font-size:.88rem;">
				Connect Gemini, Antigravity, or Claude to your Closet wardrobe, AI stylist, and packing trips.
			</p>
			<div class="row">
				<code class="code-pill" style="flex:1;">{mcpUrl}</code>
				<button class="btn btn-primary btn-sm" type="button" onclick={() => copyText(mcpUrl, 'MCP URL')}>
					Copy MCP URL
				</button>
			</div>
		</div>

		<div class="card stack">
			<h2 style="margin:0; font-size:1.02rem;">Connected AI Apps ({clients.length})</h2>
			{#if clients.length === 0}
				<p class="muted" style="margin:0; font-size:.88rem;">No AI apps connected yet.</p>
			{:else}
				{#each clients as c (c.client_id)}
					<div class="token-row">
						<strong>{c.client_name}</strong>
						<button class="btn btn-sm btn-danger" type="button" onclick={() => revokeClient(c.client_id)}>
							Disconnect
						</button>
					</div>
				{/each}
			{/if}
		</div>

		<div class="card stack">
			<h3 style="margin:0; font-size:.96rem;">Personal Access Tokens</h3>
			{#if newlyMintedPat}
				<div class="ok-banner">
					<div><strong>Copy this token now (shown once):</strong></div>
					<code style="word-break:break-all; display:block; margin:.35rem 0;">{newlyMintedPat}</code>
					<button class="btn btn-sm" type="button" onclick={() => copyText(newlyMintedPat, 'Token')}>
						Copy Token
					</button>
				</div>
			{/if}
			<form class="row" onsubmit={createPat}>
				<input class="input" style="flex:1;" bind:value={patName} placeholder="Token name" required />
				<label class="row" style="font-size:.84rem;">
					<input type="checkbox" bind:checked={patWrite} /> Write
				</label>
				<button class="btn btn-sm" type="submit">Mint Token</button>
			</form>
			{#each pats as p (p.id)}
				<div class="token-row">
					<span><strong>{p.name}</strong> <code class="muted">{p.display_prefix}</code></span>
					<button class="btn btn-sm btn-danger" type="button" onclick={() => revokePat(p.id)}>
						Revoke
					</button>
				</div>
			{/each}
		</div>
	</section>
{/snippet}

<ProfileSettingsPanel
	user={auth?.user ?? null}
	enabledFields={auth?.profile_fields}
	{extraTabs}
	onUpdated={handleProfileUpdated}
	onLogout={() => logout(false)}
	onLogoutAll={() => logout(true)}
/>

<style>
	.settings-section {
		display: flex;
		flex-direction: column;
		gap: 0.9rem;
		min-width: 0;
	}
	.stack {
		display: flex;
		flex-direction: column;
		gap: 0.75rem;
	}
	.two-col {
		display: grid;
		grid-template-columns: 1fr;
		gap: 0.65rem;
	}
	@media (min-width: 600px) {
		.two-col {
			grid-template-columns: 2fr 1fr;
		}
	}
	.divider {
		border: none;
		border-top: 1px solid var(--border-subtle);
		margin: 0.15rem 0;
	}
	.consid-row {
		display: flex;
		align-items: flex-start;
		gap: 0.65rem;
		padding: 0.55rem 0.7rem;
		border-radius: var(--r-md);
		background: var(--surface-subtle);
		border: 1px solid var(--border-subtle);
		cursor: pointer;
	}
	.swatch {
		width: 12px;
		height: 12px;
		border-radius: 999px;
		display: inline-block;
	}
	.code-pill {
		background: var(--code-bg);
		padding: 0.5rem 0.7rem;
		border-radius: 8px;
		font-size: 0.84rem;
		word-break: break-all;
	}
	.token-row {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 0.5rem;
		padding-top: 0.5rem;
		border-top: 1px solid var(--border-subtle);
	}
</style>
