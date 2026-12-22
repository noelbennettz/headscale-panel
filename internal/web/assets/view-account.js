// My account: the signed-in account's name, role, zones and its own password
// change. Every role can reach this page; changing the password ends this
// account's session and returns to the login page.
import { el, button } from "./dom.js";
import { t } from "./i18n.js";
import { api } from "./api.js";
import { pageHead, field, textInput, roleLabel, roleDescription, zoneNames } from "./ui.js";
import * as router from "./router.js";

function detailRow(label, value) {
	const content = value instanceof Node ? value : el("span", { text: value == null || value === "" ? "—" : String(value) });
	return el("tr", {}, el("td", { class: "dim", text: label }), el("td", {}, content));
}

function accountCard(app) {
	const me = app.state.me || {};
	const zones = me.all_headscale_users
		? t("All zones")
		: zoneNames(app, me.headscale_user_ids || []).join(", ") || "—";
	const table = el("table", { class: "data detail" }, el("tbody", {},
		detailRow(t("Username"), me.username || "—"),
		detailRow(t("Role"), roleLabel(me.role)),
		detailRow(t("Zones"), zones),
		detailRow(t("Sign-in"), me.builtin ? t("Built-in administrator") : t("Panel account")),
	));
	return el("div", { class: "card" },
		el("div", { class: "card-head" }, el("h3", { text: t("Account") })),
		el("div", { class: "card-body stack" },
			table,
			el("p", { class: "hint", text: roleDescription(me.role) }),
		),
	);
}

function passwordCard(app) {
	const current = textInput({ type: "password" });
	const next = textInput({ type: "password" });
	const repeat = textInput({ type: "password" });
	const hint = el("span", { class: "hint", text: t("At least 12 characters. Changing your password signs this account out.") });
	const form = el("div", { class: "stack" },
		field(t("Current password"), current),
		field(t("New password"), next),
		field(t("Repeat the new password"), repeat),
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
					if (next.value !== repeat.value) {
						hint.className = "hint error";
						hint.textContent = t("The two entries do not match.");
						return;
					}
					try {
						await api("/me/password", { method: "POST", body: { current: current.value, new: next.value } });
						window.location.assign(router.BASE + "/login");
					} catch (err) {
						hint.className = "hint error";
						hint.textContent = err.message;
					}
				},
			}),
		),
	);
	return el("div", { class: "card" },
		el("div", { class: "card-head" }, el("h3", { text: t("Change password") })),
		el("div", { class: "card-body stack" }, form),
	);
}

export function renderAccount(app) {
	return el("div", { class: "stack" },
		pageHead(t("My account"), t("Your sign-in name, role and password.")),
		accountCard(app),
		passwordCard(app),
	);
}
