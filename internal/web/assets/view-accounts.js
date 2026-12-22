// Panel users: the additional accounts that can sign in beside the built-in
// administrator. Each one has a role: administrator, operator limited to
// selected headscale users (zones), or viewer. The backend refuses every call
// a role does not include; this page hides controls the account cannot use.
import { el, button, dialog, confirm, menu, snack } from "./dom.js";
import { t } from "./i18n.js";
import { api } from "./api.js";
import { createTable, badge } from "./tables.js";
import { pageHead, field, textInput, select, checkbox, chips, roleLabel, roleDescription, zoneNames } from "./ui.js";
import { epoch } from "./format.js";
import * as router from "./router.js";

const ROLES = ["admin", "operator", "viewer"];

function scopeCell(app, account) {
	if (account.role !== "operator") return t("All zones");
	const names = zoneNames(app, account.headscale_user_ids || []);
	return names.length ? chips(names) : el("span", { class: "dim", text: t("No zones") });
}

function editAccountDialog(app, account) {
	const isNew = !account;
	const self = !isNew && app.state.me.user_id === account.id;
	const username = textInput({ value: isNew ? "" : account.username });
	const password = textInput({ type: "password" });
	const roleSelect = select(ROLES.map((value) => ({ value, label: roleLabel(value) })), isNew ? "viewer" : account.role);
	roleSelect.id = "account-role";
	roleSelect.disabled = self;
	const roleHint = el("span", { class: "hint" });

	const selectedIds = new Set((account && account.headscale_user_ids) || []);
	const scopeBoxes = new Map();
	const users = app.state.users || [];
	const scopePicker = users.length
		? el("div", { class: "check-grid" }, ...users.map((user) => {
			const input = el("input", { type: "checkbox", checked: selectedIds.has(Number(user.id)) });
			scopeBoxes.set(Number(user.id), input);
			const label = user.display_name ? `${user.name} (${user.display_name})` : user.name;
			return el("label", { class: "switch" }, input, el("span", { text: label }));
		}))
		: el("p", { class: "hint", text: t("No headscale users exist yet.") });
	const scopeBlock = el("div", { class: "field" },
		el("label", { text: t("Zones (headscale users)") }),
		scopePicker,
		el("span", { class: "hint", text: t("Machines and auth keys owned by the selected headscale users.") }),
	);

	const enabled = checkbox(t("Enable this account"), isNew ? true : !account.disabled);
	if (self) enabled.input.disabled = true;

	function sync() {
		const role = roleSelect.value;
		scopeBlock.hidden = role !== "operator";
		roleHint.textContent = roleDescription(role) + (self ? " " + t("You cannot change your own role or disable your own account.") : "");
		enabled.input.disabled = self;
	}
	roleSelect.addEventListener("change", sync);
	sync();

	const error = el("span", { class: "hint error" });
	error.hidden = true;
	const roleField = el("div", { class: "field" },
		el("label", { for: roleSelect.id, text: t("Role") }),
		roleSelect,
		roleHint,
	);
	const passwordHint = isNew ? t("At least 12 characters.") : t("Leave empty to keep the current password.");

	let handle;
	handle = dialog({
		title: isNew ? t("New panel user") : t("Edit panel user {{.Name}}", { Name: account.username }),
		body: el("div", { class: "stack" },
			field(t("Username"), username, t("1 to 64 characters, no spaces, colon or pipe.")),
			roleField,
			field(t("Password"), password, passwordHint),
			scopeBlock,
			el("div", { class: "field" }, enabled.node),
			error,
		),
		actions: [
			button(t("Cancel"), { role: "tonal", onClick: () => handle.close() }),
			button(t(isNew ? "Create" : "Save"), {
				role: "filled",
				onClick: async () => {
					error.hidden = true;
					const name = username.value.trim();
					if (!name) {
						error.hidden = false;
						error.textContent = t("A username is required.");
						return;
					}
					const secret = password.value;
					if ((isNew || secret) && secret.length < 12) {
						error.hidden = false;
						error.textContent = t("At least 12 characters.");
						return;
					}
					const payload = {
						username: name,
						role: roleSelect.value,
						disabled: !enabled.input.checked,
						headscale_user_ids: [],
					};
					if (roleSelect.value === "operator") {
						const ids = [...scopeBoxes].filter(([, input]) => input.checked).map(([id]) => id);
						if (ids.length === 0) {
							error.hidden = false;
							error.textContent = t("Choose at least one zone.");
							return;
						}
						payload.headscale_user_ids = ids;
					}
					if (isNew || secret) payload.password = secret;
					try {
						if (isNew) await api("/accounts", { method: "POST", body: payload });
						else await api(`/accounts/${account.id}`, { method: "PUT", body: payload });
						handle.close();
						if (self) {
							window.location.assign(router.BASE + "/login");
							return;
						}
						snack(t(isNew ? "Panel user created." : "Panel user updated."));
						await app.refresh();
					} catch (err) {
						error.hidden = false;
						error.textContent = err.message;
					}
				},
			}),
		],
	});
}

async function setDisabled(app, account, disabled) {
	try {
		await api(`/accounts/${account.id}`, { method: "PUT", body: { disabled } });
		snack(t(disabled ? "Panel user disabled." : "Panel user enabled."));
		await app.refresh();
	} catch (err) {
		snack(err.message, { bad: true });
	}
}

async function deleteAccount(app, account) {
	const ok = await confirm(t("Delete panel user {{.Name}}?", { Name: account.username }),
		t("This account can no longer sign in. It cannot be undone."), { ok: t("Delete") });
	if (!ok) return;
	try {
		await api(`/accounts/${account.id}`, { method: "DELETE" });
		snack(t("Panel user deleted."));
		await app.refresh();
	} catch (err) {
		snack(err.message, { bad: true });
	}
}

export async function renderAccounts(app) {
	const data = await api("/accounts");
	const rows = (data && data.accounts) || [];
	const self = app.state.me.user_id;

	const table = createTable({
		columns: [
			{
				key: "username", label: "Username", sortValue: (account) => account.username.toLowerCase(),
				render: (account) => el("span", {},
					el("strong", { text: account.username }),
					account.builtin ? el("span", { class: "dim", text: ` · ${t("Built-in administrator")}` }) : null,
				),
			},
			{
				key: "role", label: "Role", sortValue: (account) => roleLabel(account.role),
				render: (account) => roleLabel(account.role),
			},
			{ key: "zones", label: "Zones", render: (account) => scopeCell(app, account) },
			{
				key: "status", label: "Status", sortValue: (account) => (account.disabled ? 1 : 0),
				render: (account) => badge(account.disabled ? t("Disabled") : t("Active"), account.disabled ? "bad" : "ok"),
			},
			{
				key: "created_at", label: "Created", sortValue: (account) => account.created_at || 0,
				render: (account) => (account.builtin ? "—" : epoch(account.created_at)),
			},
		],
		rows,
		searchable: rows.length >= 5,
		searchPlaceholder: "Filter panel users",
		empty: "No panel users yet.",
		initialSort: "username",
		filter: (account) => [account.username, roleLabel(account.role), account.disabled ? t("Disabled") : t("Active")].join(" ").toLowerCase(),
		rowMenu: (account, anchor) => {
			const items = [{ label: t("Edit"), iconName: "edit", do: () => editAccountDialog(app, account) }];
			if (account.id !== self) {
				items.push({
					label: t(account.disabled ? "Enable account" : "Disable account"),
					iconName: account.disabled ? "check" : "close",
					do: () => setDisabled(app, account, !account.disabled),
				});
				items.push({ separator: true });
				items.push({ label: t("Delete"), iconName: "delete", danger: true, do: () => deleteAccount(app, account) });
			}
			menu(anchor, items);
		},
		hasActions: (account) => !account.builtin,
	});

	return el("div", { class: "stack" },
		pageHead(t("Panel users"), t("Accounts that can sign in to this panel."), [
			button(t("New panel user"), { role: "filled", iconName: "add", onClick: () => editAccountDialog(app, null) }),
		]),
		table.el,
	);
}
