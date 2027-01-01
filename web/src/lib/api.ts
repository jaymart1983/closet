import type { AiComposerModel, ProfileFields, SessionUser } from '@mwap/ui';

export type { AiComposerModel, ProfileFields };
export type AuthUser = SessionUser;

export interface AuthState {
	authenticated: boolean;
	google_enabled: boolean;
	dev_login_enabled: boolean;
	turnstile_enabled: boolean;
	turnstile_site_key: string;
	sso_enabled: boolean;
	public_signup_enabled?: boolean;
	password_auth_enabled?: boolean;
	passkey_enabled?: boolean;
	email_otp_enabled?: boolean;
	sms_otp_enabled?: boolean;
	totp_enabled?: boolean;
	profile_fields?: ProfileFields;
	ai_enabled: boolean;
	ai_model: string;
	image_model: string;
	public_origin: string;
	app_slug: string;
	app_name: string;
	version?: string;
	user: AuthUser | null;
}

export type WardrobeCategory =
	| 'top'
	| 'bottom'
	| 'dress'
	| 'outerwear'
	| 'shoes'
	| 'bag'
	| 'accessory'
	| 'activewear'
	| 'other';

export type GarmentSlot =
	| 'upper'
	| 'lower'
	| 'dress'
	| 'outerwear'
	| 'socks'
	| 'shoes'
	| 'underwear'
	| 'bra'
	| 'accessory';

export interface WardrobeItem {
	id: string;
	user_id: string;
	title: string;
	category: WardrobeCategory;
	garment_slot: GarmentSlot;
	subcategory: string;
	colors: string[];
	pattern: string;
	fabric_weight: 'light' | 'medium' | 'heavy';
	formality: 'casual' | 'smart_casual' | 'business' | 'formal' | 'active';
	seasons: string[];
	tags: string[];
	notes: string;
	active_image_variant: 'cutout' | 'polished' | 'original';
	has_cutout: boolean;
	has_polished: boolean;
	has_original: boolean;
	active_image_url: string;
	cutout_image_url?: string;
	polished_image_url?: string;
	original_image_url?: string;
	source_type: string;
	source_ref?: string;
	source_tile_id?: string | null;
	source_album_url?: string;
	in_laundry: boolean;
	wear_count: number;
	last_worn_at?: string | null;
	favorite: boolean;
	archived: boolean;
	created_at: string;
	updated_at: string;
}

export interface Consideration {
	id: string;
	label: string;
	description: string;
	enabled: boolean;
}

export interface StylistPreferences {
	user_id: string;
	home_location: string;
	home_lat?: number | null;
	home_lon?: number | null;
	temp_unit: 'F' | 'C';
	enable_laundry_tracking: boolean;
	considerations: Consideration[];
	custom_style_rules: string;
	updated_at: string;
}

export interface WeatherDay {
	date: string;
	temp_high: number;
	temp_low: number;
	precip_prob: number;
	weather_code: number;
	condition: string;
	icon: string;
	wind_speed_max: number;
}

export interface WeatherSnapshot {
	location: string;
	latitude?: number;
	longitude?: number;
	temp_unit: string;
	current_temp?: number;
	feels_like?: number;
	wind_speed?: number;
	condition?: string;
	icon?: string;
	summary: string;
	seasonal_note?: string;
	days?: WeatherDay[];
	fetched_at?: string;
}

export interface Outfit {
	id: string;
	user_id: string;
	name: string;
	occasion: string;
	notes: string;
	item_ids: string[];
	weather_context?: WeatherSnapshot | null;
	favorite: boolean;
	worn_dates: string[];
	created_at: string;
	updated_at: string;
}

export interface SuggestedOutfit {
	name: string;
	reasoning: string;
	item_ids: string[];
	styling_tip: string;
	weather_fit: string;
}

export interface StylistThread {
	id: string;
	user_id: string;
	title: string;
	created_at: string;
	updated_at: string;
}

export interface StylistMessage {
	id: string;
	thread_id: string;
	role: 'user' | 'assistant';
	content: string;
	suggested_outfits: SuggestedOutfit[];
	weather_snapshot?: WeatherSnapshot | null;
	model: string;
	created_at: string;
}

export interface PackingItem {
	id: string;
	wardrobe_item_id?: string;
	name: string;
	category: string;
	quantity: number;
	packed: boolean;
	notes?: string;
}

export interface DayPlan {
	day: number;
	label: string;
	weather: string;
	outfit_item_ids: string[];
	notes: string;
}

export interface PackingChatMessage {
	role: 'user' | 'assistant';
	content: string;
	model?: string;
	created_at: string;
}

export interface PackingTrip {
	id: string;
	user_id: string;
	title: string;
	destination: string;
	dest_lat?: number | null;
	dest_lon?: number | null;
	start_date?: string;
	end_date?: string;
	days_count: number;
	occasion_notes: string;
	weather_forecast?: WeatherSnapshot | null;
	packing_items: PackingItem[];
	day_plans: DayPlan[];
	chat_history: PackingChatMessage[];
	created_at: string;
	updated_at: string;
}

export interface SharedAlbumPhoto {
	id: string;
	base_url: string;
	preview_url: string;
	stable_key?: string;
}

// --- Personal Space Tiles ---

export type SpaceBlockType = 'text' | 'checklist' | 'link' | 'album_link' | 'photo';

export interface SpaceChecklistItem {
	id: string;
	text: string;
	checked: boolean;
}

export interface SpaceBlock {
	id: string;
	type: SpaceBlockType;
	title: string;
	content?: string;
	items?: SpaceChecklistItem[];
	url?: string;
	image_path?: string;
	image_url?: string;
	created_at?: string;
}

export interface SpaceTile {
	id: string;
	user_id: string;
	title: string;
	slug: string;
	icon: string;
	color_accent: string;
	description: string;
	blocks: SpaceBlock[];
	pinned: boolean;
	sort_order: number;
	created_at: string;
	updated_at: string;
}

// --- Tile-Linked AI Routines ---

export type RoutineType = 'closet_sync' | 'style_profile' | 'custom';
export type RoutineSchedule = 'manual' | 'hourly' | 'every_6h' | 'daily';

export interface RoutineSummary {
	message?: string;
	added_count: number;
	updated_count: number;
	removed_count: number;
	highlights?: string[];
	finished_at?: string;
}

export interface RoutineLogEntry {
	time: string;
	level: 'info' | 'ok' | 'warn' | 'error';
	message: string;
}

export interface AIRoutine {
	id: string;
	user_id: string;
	name: string;
	description: string;
	routine_type: RoutineType;
	linked_tile_ids: string[];
	instructions: string;
	schedule: RoutineSchedule;
	enabled: boolean;
	auto_polish: boolean;
	sync_removals: boolean;
	last_run_at?: string | null;
	last_status: string;
	last_summary?: RoutineSummary | null;
	created_at: string;
	updated_at: string;
}

export interface RoutineRun {
	id: string;
	routine_id: string;
	user_id: string;
	status: 'running' | 'completed' | 'failed';
	added_count: number;
	updated_count: number;
	removed_count: number;
	log_entries: RoutineLogEntry[];
	error_message?: string;
	started_at: string;
	finished_at?: string | null;
}

// --- Virtual Try-On Fitting Room ---

export interface TryOnAvatar {
	id: string;
	user_id: string;
	label: string;
	active_variant: 'prepared' | 'original';
	prep_notes: string;
	is_default: boolean;
	has_original: boolean;
	has_prepared: boolean;
	active_image_url: string;
	original_image_url?: string;
	prepared_image_url?: string;
	created_at: string;
	updated_at: string;
}

export interface TryOnSelectedItem {
	source: 'closet' | 'explore';
	id: string;
	slot: GarmentSlot;
	title: string;
	image_url?: string;
}

export interface TryOnSession {
	id: string;
	user_id: string;
	avatar_id?: string | null;
	name: string;
	selected_items: TryOnSelectedItem[];
	result_image_url: string;
	notes: string;
	favorite: boolean;
	created_at: string;
}

// --- AI Style Explore & Shopper ---

export type ExploreMode = 'match_style' | 'expand_style';

export interface ExploreStyleProfile {
	headline: string;
	summary: string;
	signature_vibes: string[];
	color_palette: string[];
	mode_note?: string;
}

export interface ExploreRecommendation {
	id: string;
	user_id: string;
	linked_tile_ids: string[];
	mode: ExploreMode;
	prompt: string;
	title: string;
	brand: string;
	retailer: string;
	category: string;
	garment_slot: GarmentSlot;
	color: string;
	price_estimate: string;
	product_url: string;
	image_url: string;
	display_image_url: string;
	why_it_fits: string;
	style_tags: string[];
	saved_wishlist: boolean;
	affiliate_ready_url: string;
	created_at: string;
}

// --- Constants & Helpers ---

export const CATEGORIES: ReadonlyArray<{ id: 'all' | WardrobeCategory; label: string }> = [
	{ id: 'all', label: 'All Pieces' },
	{ id: 'top', label: 'Tops' },
	{ id: 'bottom', label: 'Bottoms' },
	{ id: 'dress', label: 'Dresses' },
	{ id: 'outerwear', label: 'Outerwear' },
	{ id: 'shoes', label: 'Shoes' },
	{ id: 'bag', label: 'Bags' },
	{ id: 'accessory', label: 'Accessories' },
	{ id: 'activewear', label: 'Activewear' },
	{ id: 'other', label: 'Other' }
];

export const GARMENT_SLOTS: ReadonlyArray<{ id: 'all' | GarmentSlot; label: string }> = [
	{ id: 'all', label: 'All' },
	{ id: 'upper', label: 'Upper' },
	{ id: 'lower', label: 'Lower' },
	{ id: 'dress', label: 'Dress' },
	{ id: 'outerwear', label: 'Outerwear' },
	{ id: 'socks', label: 'Socks' },
	{ id: 'shoes', label: 'Shoes' },
	{ id: 'underwear', label: 'Underwear' },
	{ id: 'bra', label: 'Bra' },
	{ id: 'accessory', label: 'Accessories' }
];

export const COLOR_SWATCHES: ReadonlyArray<{ id: string; label: string; hex: string; keywords: string[] }> = [
	{ id: 'black', label: 'Black', hex: '#1f2328', keywords: ['black', 'charcoal', 'onyx', 'ebony'] },
	{ id: 'white', label: 'White / Cream', hex: '#f8f5ef', keywords: ['white', 'cream', 'ivory', 'ecru', 'oat', 'off-white'] },
	{ id: 'beige', label: 'Beige / Tan', hex: '#d4bfa3', keywords: ['beige', 'tan', 'camel', 'khaki', 'sand', 'taupe', 'neutral'] },
	{ id: 'brown', label: 'Brown', hex: '#6f4e37', keywords: ['brown', 'espresso', 'chocolate', 'cognac', 'chestnut', 'mocha'] },
	{ id: 'gray', label: 'Gray', hex: '#8b949e', keywords: ['gray', 'grey', 'silver', 'slate', 'heather'] },
	{ id: 'blue', label: 'Blue / Denim', hex: '#2563eb', keywords: ['blue', 'navy', 'denim', 'indigo', 'chambray', 'cobalt', 'sky'] },
	{ id: 'green', label: 'Green', hex: '#15803d', keywords: ['green', 'olive', 'sage', 'emerald', 'forest', 'mint', 'moss'] },
	{ id: 'red', label: 'Red / Burgundy', hex: '#b91c1c', keywords: ['red', 'burgundy', 'wine', 'maroon', 'crimson', 'rust', 'terracotta'] },
	{ id: 'pink', label: 'Pink / Rose', hex: '#ec4899', keywords: ['pink', 'rose', 'blush', 'coral', 'mauve', 'berry'] },
	{ id: 'yellow', label: 'Yellow / Gold', hex: '#eab308', keywords: ['yellow', 'gold', 'mustard', 'butter', 'ochre', 'amber'] },
	{ id: 'purple', label: 'Purple', hex: '#7c3aed', keywords: ['purple', 'lavender', 'plum', 'lilac', 'violet'] }
];

export function matchesColorSwatch(colors: string[] | string, swatchId: string): boolean {
	if (!swatchId || swatchId === 'all') return true;
	const sw = COLOR_SWATCHES.find((c) => c.id === swatchId);
	if (!sw) return true;
	const hay = (Array.isArray(colors) ? colors.join(' ') : colors || '').toLowerCase();
	return sw.keywords.some((k) => hay.includes(k));
}

export const AI_COMPOSER_MODELS: AiComposerModel[] = [
	{ id: 'gemini-2.5-flash', label: 'Gemini 2.5', tier: 'Flash', description: 'Fast everyday styling & discovery' },
	{ id: 'gemini-2.5-pro', label: 'Gemini 2.5', tier: 'Pro', description: 'Deeper capsule & editorial reasoning' },
	{ id: 'gemini-2.5-flash-lite', label: 'Gemini 2.5', tier: 'Lite', description: 'Quick lightweight replies' }
];

export function weatherEmoji(icon?: string): string {
	switch (icon) {
		case 'sun':
			return '☀️';
		case 'cloud-sun':
			return '⛅';
		case 'cloud':
			return '☁️';
		case 'rain':
			return '🌧️';
		case 'snow':
			return '❄️';
		case 'storm':
			return '⛈️';
		case 'calendar':
			return '📅';
		default:
			return '🌤️';
	}
}

export class ApiError extends Error {
	status: number;
	code?: string;
	constructor(status: number, message: string, code?: string) {
		super(message);
		this.status = status;
		this.code = code;
	}
}

export async function apiFetch<T>(path: string, init: RequestInit = {}): Promise<T> {
	const headers = new Headers(init.headers);
	if (init.body && !(init.body instanceof FormData) && !headers.has('Content-Type')) {
		headers.set('Content-Type', 'application/json');
	}
	const res = await fetch(path, {
		...init,
		headers,
		credentials: 'same-origin'
	});
	if (!res.ok) {
		let msg = `Request failed (${res.status})`;
		let code: string | undefined;
		try {
			const data = await res.json();
			if (typeof data?.detail === 'string') msg = data.detail;
			else if (typeof data?.error_description === 'string') msg = data.error_description;
			if (typeof data?.code === 'string') code = data.code;
		} catch {
			// ignore non-json error
		}
		throw new ApiError(res.status, msg, code);
	}
	return (await res.json()) as T;
}

export async function fetchAuthState(): Promise<AuthState> {
	const [me, meta] = await Promise.all([
		apiFetch<{
			authenticated: boolean;
			app_slug?: string;
			app_name?: string;
			dev_login?: boolean;
			google_enabled?: boolean;
			turnstile_enabled?: boolean;
			turnstile_site_key?: string;
			sso_enabled?: boolean;
			public_signup_enabled?: boolean;
			password_auth_enabled?: boolean;
			passkey_enabled?: boolean;
			email_otp_enabled?: boolean;
			sms_otp_enabled?: boolean;
			totp_enabled?: boolean;
			profile_fields?: ProfileFields;
			version?: string;
			user?: AuthUser | null;
		}>('/api/me'),
		apiFetch<{
			google_enabled: boolean;
			dev_login_enabled: boolean;
			ai_enabled: boolean;
			ai_model: string;
			image_model: string;
			public_origin: string;
			app_name: string;
			app_slug: string;
			version?: string;
		}>('/api/meta')
	]);

	return {
		authenticated: Boolean(me.authenticated),
		google_enabled:
			typeof me.google_enabled === 'boolean' ? me.google_enabled : Boolean(meta.google_enabled),
		dev_login_enabled: Boolean(meta.dev_login_enabled ?? me.dev_login),
		turnstile_enabled: Boolean(me.turnstile_enabled),
		turnstile_site_key: me.turnstile_site_key ?? '',
		sso_enabled: Boolean(me.sso_enabled),
		public_signup_enabled: Boolean(me.public_signup_enabled),
		password_auth_enabled: Boolean(me.password_auth_enabled),
		passkey_enabled: Boolean(me.passkey_enabled),
		email_otp_enabled: Boolean(me.email_otp_enabled),
		sms_otp_enabled: Boolean(me.sms_otp_enabled),
		totp_enabled: Boolean(me.totp_enabled),
		profile_fields: me.profile_fields,
		ai_enabled: Boolean(meta.ai_enabled),
		ai_model: meta.ai_model || 'gemini-2.5-flash',
		image_model: meta.image_model || 'gemini-2.5-flash-image',
		public_origin: meta.public_origin,
		app_slug: me.app_slug || meta.app_slug || 'closet',
		app_name: me.app_name || meta.app_name || 'Closet',
		version: me.version || meta.version,
		user: me.user ?? null
	};
}
