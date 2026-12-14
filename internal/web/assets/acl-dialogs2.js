// More Access control dialogs: SSH rules, hosts, auto approvers and the
// groups / tagOwners editors.
import { el } from "./dom.js";
import { t } from "./i18n.js";
import { field, textInput, select } from "./ui.js";
import { dialogWithSave, splitList } from "./acl-dialogs.js";

export function sshRuleDialog(value, onSave) {
	const rule = value || {};
	const action = select([
		{ value: "accept", label: "accept" },
		{ value: "check", label: "check" },
	], rule.action || "accept");
	const src = textInput({ value: (rule.src || []).join(", "), placeholder: "tag:ops" });
	const dst = textInput({ value: (rule.dst || []).join(", "), placeholder: "tag:server" });
	const users = textInput({ value: (rule.users || []).join(", "), placeholder: "autogroup:nonroot" });
	const period = textInput({ value: rule.checkPeriod || "", placeholder: "12h" });
	const body = el("div", { class: "stack" },
		field(t("Action"), action, t("accept allows the SSH session; check re-checks on a period.")),
		field(t("Sources"), src, t("Who may connect.")),
		field(t("Destinations"), dst, t("Which machines may be reached.")),
		field(t("Users"), users, t("Remote users, e.g. autogroup:nonroot.")),
		field(t("Check period (check only)"), period, t("A duration such as 12h.")),
	);
	return dialogWithSave(t("SSH rule"), body, () => {
		const sources = splitList(src.value);
		const destinations = splitList(dst.value);
		const remote = splitList(users.value);
		if (sources.length === 0 || destinations.length === 0 || remote.length === 0) {
			return { error: t("Enter sources, destinations and users.") };
		}
		const next = { ...rule, action: action.value, src: sources, dst: destinations, users: remote };
		if (action.value === "check" && period.value.trim()) next.checkPeriod = period.value.trim();
		else delete next.checkPeriod;
		return { value: next };
	}, onSave);
}

export function hostDialog(name, value, onSave) {
	const nameInput = textInput({ value: name || "", placeholder: "db" });
	const target = textInput({ value: value || "", placeholder: "10.0.0.5" });
	const body = el("div", { class: "stack" },
		field(t("Host alias"), nameInput, t("Letters, digits, dots, underscores or hyphens.")),
		field(t("Address or CIDR"), target, t("An IP address or CIDR range.")),
	);
	return dialogWithSave(t("Host"), body, () => {
		const host = nameInput.value.trim();
		const address = target.value.trim();
		if (!/^[A-Za-z0-9][A-Za-z0-9._-]*$/.test(host)) return { error: t("Invalid host alias.") };
		if (!address) return { error: t("Enter an address or CIDR range.") };
		return { value: { name: host, target: address } };
	}, onSave);
}

export function autoRouteDialog(route, approvers, onSave) {
	const routeInput = textInput({ value: route || "", placeholder: "10.0.0.0/8" });
	const approversInput = textInput({ value: (approvers || []).join(", "), placeholder: "tag:router" });
	const body = el("div", { class: "stack" },
		field(t("Route CIDR"), routeInput, t("A CIDR range such as 10.0.0.0/8.")),
		field(t("Approvers"), approversInput, t("Comma-separated tags, groups or users.")),
	);
	return dialogWithSave(t("Auto-approved route"), body, () => {
		const cidr = routeInput.value.trim();
		const list = splitList(approversInput.value);
		if (!cidr.includes("/")) return { error: t("Enter a CIDR range.") };
		if (list.length === 0) return { error: t("Enter at least one approver.") };
		return { value: { route: cidr, approvers: list } };
	}, onSave);
}

export function autoExitDialog(approvers, onSave) {
	const approversInput = textInput({ value: (approvers || []).join(", "), placeholder: "tag:router" });
	const body = el("div", { class: "stack" },
		field(t("Exit node approvers"), approversInput, t("Comma-separated tags, groups or users. Empty removes the list.")),
	);
	return dialogWithSave(t("Auto-approved exit nodes"), body, () => ({
		value: splitList(approversInput.value),
	}), onSave);
}

export function groupDialog(name, members, onSave) {
	const nameInput = textInput({ value: name || "", placeholder: "group:dev" });
	const membersInput = textInput({ value: (members || []).join(", "), placeholder: "alice@" });
	const body = el("div", { class: "stack" },
		field(t("Group name"), nameInput, t("Starts with group:, e.g. group:dev.")),
		field(t("Members"), membersInput, t("Comma-separated users (alice@), tags or groups.")),
	);
	return dialogWithSave(t("Group"), body, () => {
		let group = nameInput.value.trim();
		if (!group.startsWith("group:")) group = `group:${group}`;
		if (!/^group:[A-Za-z0-9][A-Za-z0-9._-]*$/.test(group)) {
			return { error: t("A group name looks like group:dev.") };
		}
		const normalized = splitList(membersInput.value).map((member) => (
			member.includes("@") || member.includes(":") ? member : `${member}@`
		));
		return { value: { name: group, members: normalized } };
	}, onSave);
}

export function tagDialog(name, owners, onSave) {
	const nameInput = textInput({ value: name || "", placeholder: "tag:web" });
	const ownersInput = textInput({ value: (owners || []).join(", "), placeholder: "group:dev" });
	const body = el("div", { class: "stack" },
		field(t("Tag"), nameInput, t("Starts with tag: and uses lowercase letters, digits and hyphens.")),
		field(t("Owners"), ownersInput, t("Comma-separated users (alice@), groups or tags.")),
	);
	return dialogWithSave(t("Tag owners"), body, () => {
		let tag = nameInput.value.trim();
		if (!tag.startsWith("tag:")) tag = `tag:${tag}`;
		if (!/^tag:[a-z0-9][a-z0-9-]*$/.test(tag)) {
			return { error: t("A tag looks like tag:web in lowercase.") };
		}
		const list = splitList(ownersInput.value).map((owner) => (
			owner.includes("@") || owner.includes(":") ? owner : `${owner}@`
		));
		return { value: { name: tag, owners: list } };
	}, onSave);
}
