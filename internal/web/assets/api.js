// The panel's only door to the backend: JSON requests under the hidden base
// path, the double-submit CSRF token, and the redirect back to login when the
// session is gone.
import { t } from "./i18n.js";

const BASE = document.documentElement.dataset.base || "";
const CSRF_COOKIE = "hp_csrf";
const CSRF_HEADER = "X-CSRF-Token";

class ApiError extends Error {
	constructor(message, status) {
		super(message);
		this.name = "ApiError";
		this.status = status;
	}
}

function csrf() {
	for (const part of document.cookie.split(";")) {
		const entry = part.trim();
		if (entry.startsWith(CSRF_COOKIE + "=")) {
			return decodeURIComponent(entry.slice(CSRF_COOKIE.length + 1));
		}
	}
	return "";
}

export async function api(path, { method = "GET", body } = {}) {
	const headers = {};
	if (body !== undefined) {
		headers["Content-Type"] = "application/json";
	}
	if (method !== "GET" && method !== "HEAD") {
		headers[CSRF_HEADER] = csrf();
	}

	let response;
	try {
		response = await fetch(BASE + "/api" + path, {
			method,
			headers,
			credentials: "same-origin",
			body: body === undefined ? undefined : JSON.stringify(body),
		});
	} catch (err) {
		throw new ApiError(err.message || t("The request could not be sent."), 0);
	}

	if (response.status === 401) {
		const next = encodeURIComponent(window.location.pathname + window.location.search);
		window.location.assign(`${BASE}/login?next=${next}`);
		throw new ApiError(t("Authentication required."), 401);
	}

	const text = await response.text();
	let payload = null;
	if (text) {
		try {
			payload = JSON.parse(text);
		} catch {
			payload = text;
		}
	}
	if (!response.ok) {
		const message = (payload && payload.error) || text || `HTTP ${response.status}`;
		throw new ApiError(message, response.status);
	}
	return payload;
}
