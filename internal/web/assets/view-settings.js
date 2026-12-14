// The Settings page: change the admin username and password, inspect and
// reload the TLS certificate, and read the panel's own facts.
import { el, button, snack } from "./dom.js";
import { t } from "./i18n.js";
import { api } from "./api.js";
import { badge } from "./tables.js";
import { pageHead, field, textInput, chips, copyButton } from "./ui.js";
import { epoch } from "./format.js";
import * as router from "./router.js";

function usernameCard(meta) {
	const current = textInput({ type: "password" });
	const name = textInput({ value: meta.admin_user || "" });
	const hint = el("span", { class: "hint", text: t("Confirm with the current password. Changing the username signs every session out.") });
	const form = el("div", { class: "stack" },
		field(t("Admin username"), name),
		field(t("Current password"), current),
		hint,
		el("div", { class: "row-actions" },
			button(t("Change username"), {
				role: "filled",
				onClick: async () => {
					try {
						await api("/settings/username", {
							method: "POST",
							body: { current_password: current.value, name: name.value },
						});
						window.location.assign(router.BASE + "/logout");
					} catch (err) {
						hint.className = "hint error";
						hint.textContent = err.message;
					}
				},
			}),
		),
	);
	return el("div", { class: "card" },
		el("div", { class: "card-head" }, el("h3", { text: t("Admin username") })),
		el("div", { class: "card-body stack" }, form),
	);
}

function passwordCard() {
	const current = textInput({ type: "password" });
	const next = textInput({ type: "password" });
	const confirm = textInput({ type: "password" });
	const hint = el("span", { class: "hint", text: t("At least 12 characters. Changing the password signs every session out.") });
	const form = el("div", { class: "stack" },
		field(t("Current password"), current),
		field(t("New password"), next),
		field(t("Repeat the new password"), confirm),
		hint,
		el("div", { class: "row-actions" },
			button(t("Change password"), {
				role: "filled",
				onClick: async () => {
					if (next.value.length < 12) {
						hint.className = "hint error";
						hint.textContent = t("Use at least 12 characters.");
						return;
					}
					if (next.value !== confirm.value) {
						hint.className = "hint error";
						hint.textContent = t("The two entries do not match.");
						return;
					}
					try {
						await api("/settings/password", { method: "POST", body: { current: current.value, new: next.value } });
						window.location.assign(router.BASE + "/logout");
					} catch (err) {
						hint.className = "hint error";
						hint.textContent = err.message;
					}
				},
			}),
		),
	);
	return el("div", { class: "card" },
		el("div", { class: "card-head" }, el("h3", { text: t("Admin password") })),
		el("div", { class: "card-body stack" }, form),
	);
}

function row(label, value) {
	const content = value instanceof Node ? value : el("span", { text: value == null || value === "" ? "—" : String(value) });
	return el("tr", {}, el("td", { class: "dim", text: label }), el("td", {}, content));
}

function tlsCard(app, meta) {
	if (!meta.tls && !meta.tls_error) return null;
	let content;
	if (meta.tls_error) {
		content = el("div", { class: "notice", text: meta.tls_error });
	} else {
		const cert = meta.tls;
		const tone = cert.days_left < 0 ? "bad" : cert.days_left <= 30 ? "warn" : "ok";
		const label = cert.days_left < 0
			? t("Expired")
			: t("Expires in {{.Days}} days", { Days: cert.days_left });
		content = el("table", { class: "data detail" }, el("tbody", {},
			row(t("Subject"), el("span", { class: "mono", text: cert.subject })),
			row(t("Issuer"), el("span", { class: "mono", text: cert.issuer })),
			row(t("Names"), chips(cert.names || [])),
			row(t("Expires"), el("span", {}, `${epoch(cert.not_after)} `, badge(label, tone))),
			row(t("Self-signed"), cert.self_signed ? t("yes") : t("no")),
		));
	}
	return el("div", { class: "card" },
		el("div", { class: "card-head" },
			el("h3", { text: t("TLS certificate") }),
			el("div", { class: "right" },
				button(t("Reload certificate"), {
					role: "tonal sm",
					iconName: "refresh",
					onClick: async () => {
						try {
							await api("/settings/tls/reload", { method: "POST", body: {} });
							snack(t("Certificate reloaded."));
							await app.refresh();
						} catch (err) {
							snack(err.message, { bad: true });
						}
					},
				}),
			),
		),
		el("div", { class: "card-body" }, content),
	);
}

function infoCard(meta) {
	const hidden = meta.hidden_path
		? el("span", { class: "row-actions" }, el("span", { class: "mono", text: meta.hidden_path }), copyButton(meta.hidden_path))
		: "—";
	const table = el("table", { class: "data detail" }, el("tbody", {},
		row(t("Admin user"), meta.admin_user || "—"),
		row(t("Hidden path"), hidden),
		row(t("Panel version"), meta.panel_version || "dev"),
		row(t("Headscale version"), meta.headscale_version || meta.headscale_error || "—"),
		row(t("Connection"), meta.headscale_error ? t("headscale CLI failed") : t("Local headscale CLI")),
	));
	return el("div", { class: "card" },
		el("div", { class: "card-head" }, el("h3", { text: t("Panel") })),
		el("div", { class: "card-body" }, table),
	);
}

export function renderSettings(app) {
	const meta = app.state.meta || {};
	return el("div", { class: "stack" },
		pageHead(t("Settings"), t("The panel's own account and connection.")),
		usernameCard(meta),
		passwordCard(),
		tlsCard(app, meta),
		infoCard(meta),
	);
}

