// Dialogs for the Access control page. Each returns a value through onSave;
// validation runs before anything touches the policy buffer.
import { el, button, dialog } from "./dom.js";
import { t } from "./i18n.js";
import { field, textInput } from "./ui.js";

export function splitList(value) {
	return String(value || "")
		.split(",")
		.map((entry) => entry.trim())
		.filter(Boolean);
}

export function ensureDestinationPort(value) {
	if (!value.includes(":")) return `${value}:*`;
	const last = value.slice(value.lastIndexOf(":") + 1);
	if (last === "" || /^(\*|\d+(-\d+)?|\d+(,\d+)*)$/.test(last)) return value;
	return `${value}:*`;
}

export function dialogWithSave(title, body, normalize, onSave) {
	let handle;
	const error = el("span", { class: "hint error" });
	error.hidden = true;
	handle = dialog({
		title,
		body: el("div", { class: "stack" }, body, error),
		actions: [
			button(t("Cancel"), { role: "tonal", onClick: () => handle.close() }),
			button(t("Save"), {
				role: "filled",
				onClick: () => {
					const outcome = normalize();
					if (outcome.error) {
						error.hidden = false;
						error.textContent = outcome.error;
						return;
					}
					onSave(outcome.value);
					handle.close();
				},
			}),
		],
	});
	return handle;
}

export function accessRuleDialog(value, onSave) {
	const rule = value || {};
	const action = textInput({ value: rule.action || "accept", placeholder: "accept" });
	const src = textInput({ value: (rule.src || []).join(", "), placeholder: "*" });
	const dst = textInput({ value: (rule.dst || []).join(", "), placeholder: "tag:web:443" });
	const body = el("div", { class: "stack" },
		field(t("Action"), action, t("Usually accept.")),
		field(t("Sources"), src, t("Comma-separated users, groups, tags, hosts or *.")),
		field(t("Destinations"), dst, t("Comma-separated destinations; a missing port gets :* appended.")),
	);
	return dialogWithSave(t("Access rule"), body, () => {
		const sources = splitList(src.value);
		const destinations = splitList(dst.value).map(ensureDestinationPort);
		if (!action.value.trim()) return { error: t("The action cannot be empty.") };
		if (sources.length === 0 || destinations.length === 0) {
			return { error: t("Enter at least one source and one destination.") };
		}
		return { value: { ...rule, action: action.value.trim(), src: sources, dst: destinations } };
	}, onSave);
}

export function grantDialog(value, onSave) {
	const grant = value || {};
	const src = textInput({ value: (grant.src || []).join(", "), placeholder: "*" });
	const dst = textInput({ value: (grant.dst || []).join(", "), placeholder: "tag:web" });
	const ip = textInput({ value: (grant.ip || []).join(", "), placeholder: "tcp:443" });
	const via = textInput({ value: (grant.via || []).join(", "), placeholder: "tag:router" });
	const body = el("div", { class: "stack" },
		field(t("Sources"), src, t("Comma-separated users, groups, tags, hosts or *.")),
		field(t("Destinations"), dst, t("Destinations have no port in a grant.")),
		field(t("Ports and protocols (optional)"), ip, t("Entries like tcp:443, udp:53 or *.")),
		field(t("Via (optional)"), via, t("Comma-separated routers or exit nodes.")),
	);
	return dialogWithSave(t("Grant"), body, () => {
		const sources = splitList(src.value);
		const destinations = splitList(dst.value);
		if (sources.length === 0 || destinations.length === 0) {
			return { error: t("Enter at least one source and one destination.") };
		}
		const next = { ...grant, src: sources, dst: destinations };
		const ips = splitList(ip.value);
		const vias = splitList(via.value);
		if (ips.length) next.ip = ips;
		else delete next.ip;
		if (vias.length) next.via = vias;
		else delete next.via;
		return { value: next };
	}, onSave);
}
