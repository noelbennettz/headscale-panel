// The Settings page: change the admin password, and the panel's own facts
// (versions, connected headscale, admin name).
import { el, button, snack } from "./dom.js";
import { t } from "./i18n.js";
import { api } from "./api.js";
import { pageHead, field, textInput } from "./ui.js";
import * as router from "./router.js";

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

function infoCard(meta) {
	const row = (label, value) => el("tr", {},
		el("td", { class: "dim", text: label }),
		el("td", { text: value }),
	);
	const table = el("table", { class: "data detail" }, el("tbody", {},
		row(t("Admin user"), meta.admin_user || "—"),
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
	return el("div", { class: "stack" },
		pageHead(t("Settings"), t("The panel's own account and connection.")),
		passwordCard(),
		infoCard(app.state.meta || {}),
	);
}
