<script lang="ts">
	import '../app.css';
	import { onDestroy, onMount } from 'svelte';
	import { page } from '$app/stores';
	import { AppShell, SignInCard, type NavItem, type ProfileMenuItem } from '@mwap/ui';
	import { apiFetch, fetchAuthState, type AuthState, type AuthUser } from '$lib/api';
	import { closetTheme } from '$lib/theme.svelte';

	let { children } = $props();

	let auth = $state<AuthState | null>(null);
	let loading = $state(true);
	let stopTheme: (() => void) | null = null;

	async function loadAuth() {
		loading = true;
		try {
			auth = await fetchAuthState();
		} catch {
			auth = null;
		} finally {
			loading = false;
		}
	}

	async function handleLogout() {
		try {
			await apiFetch('/auth/logout', { method: 'POST' });
		} catch {
			// reload auth state regardless
		} finally {
			await loadAuth();
		}
	}

	function handleAuthUpdated(event: Event) {
		const updated = (event as CustomEvent<AuthUser>).detail;
		if (auth && updated) {
			auth = { ...auth, user: updated };
		}
	}

	onMount(() => {
		stopTheme = closetTheme.init();
		loadAuth();
		window.addEventListener('closet:auth-updated', handleAuthUpdated);
		if ('serviceWorker' in navigator) {
			navigator.serviceWorker.register('/sw.js').catch(() => {});
		}
	});

	onDestroy(() => {
		stopTheme?.();
		if (typeof window !== 'undefined') {
			window.removeEventListener('closet:auth-updated', handleAuthUpdated);
		}
	});

	let currentPath = $derived($page.url.pathname);
	let nextPath = $derived($page.url.pathname + $page.url.search);

	// First 5 appear on mobile bottom bar; all appear in desktop sidebar
	let navItems = $derived<NavItem[]>([
		{ href: '/', label: 'Closet' },
		{ href: '/space', label: 'Space' },
		{ href: '/try-on', label: 'Try-On' },
		{ href: '/explore', label: 'Explore' },
		{ href: '/stylist', label: 'Stylist' },
		{ href: '/packing', label: 'Packing' },
		{ href: '/routines', label: 'Routines' },
		{ href: '/import', label: 'Import' }
	]);

	// Mobile-friendly quick links inside Profile menu for secondary routes
	let extraUserItems = $derived<ProfileMenuItem[]>([
		{ href: '/packing', label: 'Smart Packing Lists' },
		{ href: '/routines', label: 'AI Routines' },
		{ href: '/import', label: 'Import Pieces' }
	]);
</script>

{#if loading}
	<div class="auth-screen">
		<div class="card" style="max-width:340px; width:100%; text-align:center;">
			<p class="muted" style="margin:0;">Opening your Closet...</p>
		</div>
	</div>
{:else if !auth || !auth.authenticated}
	<SignInCard
		appName={auth?.app_name ?? 'Closet'}
		tagline="Personal Space, Virtual Try-On Fitting Room, AI Style Explore, Boutique Stylist & Smart Packing."
		logoSrc="/logo.svg"
		{nextPath}
		error={auth &&
		!auth.google_enabled &&
		!auth.dev_login_enabled &&
		!auth.passkey_enabled &&
		!auth.email_otp_enabled &&
		!auth.sms_otp_enabled &&
		!auth.totp_enabled &&
		!auth.password_auth_enabled
			? 'No sign-in methods are currently enabled on this server.'
			: ''}
		devLogin={Boolean(auth?.dev_login_enabled)}
		googleEnabled={auth?.google_enabled}
		turnstileSiteKey={auth?.turnstile_site_key ?? ''}
		publicSignup={Boolean(auth?.public_signup_enabled)}
		passwordAuthEnabled={Boolean(auth?.password_auth_enabled)}
		passkeyEnabled={Boolean(auth?.passkey_enabled)}
		emailOtpEnabled={Boolean(auth?.email_otp_enabled)}
		smsOtpEnabled={Boolean(auth?.sms_otp_enabled)}
		totpEnabled={Boolean(auth?.totp_enabled)}
		autoFetchAuthConfig={false}
		onDevSignedIn={loadAuth}
		onSignedIn={loadAuth}
	/>
{:else}
	<AppShell
		appName={auth.app_name}
		logoSrc="/logo.svg"
		{currentPath}
		{navItems}
		user={auth.user}
		settingsHref="/settings"
		profileHref="/settings#profile"
		accountHref="/settings#account"
		notificationsHref="/settings#stylist"
		{extraUserItems}
		version={auth.version}
		showInstallPrompt={true}
		onLogout={handleLogout}
	>
		{#snippet headerActions()}
			<a class="btn btn-soft btn-sm" href="/try-on">👗 Fitting Room</a>
			<a class="btn btn-primary btn-sm" href="/import">+ Add</a>
		{/snippet}

		<div class="container">
			{@render children()}
		</div>
	</AppShell>
{/if}

<style>
	.auth-screen {
		min-height: 100dvh;
		display: grid;
		place-items: center;
		padding: 1.25rem;
	}
</style>
