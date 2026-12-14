// The two date shapes the panel shows. The API sends epoch seconds (0 for
// "not set") and the browser, the only side that knows the reader's zone,
// formats them.
import { t } from "./i18n.js";

export function epoch(seconds, withTime = true) {
	const value = Number(seconds);
	if (!value || value <= 0) {
		return t("Never");
	}
	const date = new Date(value * 1000);
	const format = new Intl.DateTimeFormat(undefined, withTime
		? { dateStyle: "medium", timeStyle: "short" }
		: { dateStyle: "medium" });
	return format.format(date);
}

export function isExpired(seconds) {
	const value = Number(seconds);
	return value > 0 && value * 1000 < Date.now();
}

export function expiresSoon(seconds, windowSeconds = 7 * 86400) {
	const value = Number(seconds);
	if (!value) return false;
	const now = Date.now() / 1000;
	return value > now && value - now <= windowSeconds;
}

export function relative(seconds) {
	const value = Number(seconds);
	if (!value || value <= 0) {
		return t("Never");
	}
	const diff = Math.trunc(value - Date.now() / 1000);
	const past = diff < 0;
	const abs = Math.abs(diff);
	const units = [["d", 86400], ["h", 3600], ["m", 60]];
	for (const [suffix, size] of units) {
		if (abs >= size) {
			const n = Math.trunc(abs / size);
			return past ? t("{{.Count}}{{.Unit}} ago", { Count: n, Unit: t(suffix) })
				: t("in {{.Count}}{{.Unit}}", { Count: n, Unit: t(suffix) });
		}
	}
	return past ? t("just now") : t("in a moment");
}

export function blocklist(value) {
	if (!value || value.length === 0) {
		return "—";
	}
	return value.join(", ");
}
