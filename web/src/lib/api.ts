import type { ProfileFields, SessionUser } from '@mwap/ui';

export type { ProfileFields };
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
	google_photos_configured: boolean;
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

export interface WardrobeItem {
	id: string;
	user_id: string;
	title: string;
	category: WardrobeCategory;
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
}

export interface PickerSession {
	id: string;
	pickerUri: string;
	mediaItemsSet: boolean;
	expireTime?: string;
}

export interface PickerMediaItem {
	id: string;
	base_url: string;
	preview_url: string;
	filename: string;
	mime_type: string;
}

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

export const AI_MODELS: ReadonlyArray<{ id: string; label: string; sub: string }> = [
	{ id: 'gemini-2.5-flash', label: 'Gemini 2.5', sub: 'Flash' },
	{ id: 'gemini-2.5-pro', label: 'Gemini 2.5', sub: 'Pro' },
	{ id: 'gemini-2.5-flash-lite', label: 'Gemini 2.5', sub: 'Lite' }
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
	constructor(status: number, message: string) {
		super(message);
		this.status = status;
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
		try {
			const data = await res.json();
			if (typeof data?.detail === 'string') msg = data.detail;
			else if (typeof data?.error_description === 'string') msg = data.error_description;
		} catch {
			// ignore non-json error
		}
		throw new ApiError(res.status, msg);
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
			google_photos_configured: boolean;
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
		google_photos_configured: Boolean(meta.google_photos_configured),
		public_origin: meta.public_origin,
		app_slug: me.app_slug || meta.app_slug || 'closet',
		app_name: me.app_name || meta.app_name || 'Closet',
		version: me.version || meta.version,
		user: me.user ?? null
	};
}
