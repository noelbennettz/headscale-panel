// The Access control page edits headscale's HuJSON policy. Headscale accepts
// writes only in database policy mode; in file mode the page stays read-only
// and says why. In database mode the policy is edited through structured tabs
// (Rules, Tags & groups), a raw file editor or a preview diff; every tab shares
// one buffer and Save runs policy check then policy set.
import { el, button, snack } from "./dom.js";
import { t } from "./i18n.js";
import { api } from "./api.js";
import { pageHead, note, textArea } from "./ui.js";
import { parseHuJSON, stringifyPolicy, formatPolicyText, lineDiff } from "./hujson.js";
import { renderRulesTab } from "./view-acl-rules.js";
import { renderTagsTab } from "./view-acl-tags.js";

export async function renderACL(app) {
	const policy = await api("/policy");
	const head = pageHead(t("Access control"), t("Headscale's ACL policy, as stored by the server."));

	if (!policy.available) {
		return el("div", { class: "stack" },
			head,
			note(t("The policy could not be read from headscale. If headscale keeps the policy in a file (policy.mode: file), set policy.mode: database in its config to edit it here.")),
			el("div", { class: "card" }, el("div", { class: "card-body" },
				el("p", { class: "muted mono", text: policy.error || t("No policy returned.") }),
			)),
		);
	}

	const state = {
		app,
		readOnly: !app.can("policy.manage"),
		saved: String(policy.text || "").trimEnd(),
		buffer: String(policy.text || "").trim() || "{}\n",
		tab: "rules",
	};
	return buildView(state, head);
}

function buildView(state, head) {
	const tabs = [
		["rules", t("Rules")],
		["tags", t("Tags & groups")],
		["file", t("Edit file")],
		["preview", t("Preview changes")],
	];
	const tabButtons = tabs.map(([key, label]) => {
		const node = button(label, { role: "ghost sm", onClick: () => { state.tab = key; paint(); } });
		node.dataset.tab = key;
		return node;
	});
	const tabBar = el("div", { class: "tabs" }, ...tabButtons);
	const errorLine = el("span", { class: "hint error" });
	errorLine.hidden = true;
	const body = el("div");

	function parsed() {
		try {
			return { policy: parseHuJSON(state.buffer) };
		} catch (err) {
			return { error: err.message };
		}
	}

	function update(transform) {
		if (state.readOnly) return;
		const result = parsed();
		if (result.error) {
			errorLine.hidden = false;
			errorLine.textContent = result.error;
			return;
		}
		transform(result.policy);
		state.buffer = stringifyPolicy(result.policy);
		errorLine.hidden = true;
		paint();
	}

	function renderTab() {
		if (state.tab === "file") return renderFileTab();
		if (state.tab === "preview") return renderPreviewTab();
		const result = parsed();
		if (result.error) {
			return el("div", { class: "stack" },
				note(t("The policy text is not valid JSON. Fix it in the file editor.")),
				el("p", { class: "mono", text: result.error }),
			);
		}
		if (state.tab === "tags") return renderTagsTab(state, result.policy, update);
		return renderRulesTab(state, result.policy, update);
	}

	function renderFileTab() {
		const area = textArea({ value: state.buffer, rows: 26 });
		area.readOnly = state.readOnly;
		area.addEventListener("input", () => {
			if (state.readOnly) return;
			state.buffer = area.value;
			errorLine.hidden = true;
		});
		const format = button(t("Format"), {
			role: "tonal",
			onClick: () => {
				try {
					state.buffer = formatPolicyText(state.buffer);
					area.value = state.buffer;
					errorLine.hidden = true;
					snack(t("Formatted; comments were dropped."));
				} catch (err) {
					errorLine.hidden = false;
					errorLine.textContent = err.message;
				}
			},
		});
		return el("div", { class: "stack" },
			el("p", { class: "muted", text: t("Edit the raw HuJSON. Formatting re-indents and drops comments.") }),
			state.readOnly ? null : el("div", { class: "row-actions" }, format),
			area,
		);
	}

	function renderPreviewTab() {
		const result = parsed();
		if (result.error) {
			return el("div", { class: "stack" },
				note(t("The policy text is not valid JSON. Fix it in the file editor.")),
				el("p", { class: "mono", text: result.error }),
			);
		}
		const diff = el("pre", { class: "diff" });
		for (const line of lineDiff(state.saved, state.buffer)) {
			const cls = line.type === "add" ? "diff-add" : line.type === "del" ? "diff-del" : "diff-same";
			const prefix = line.type === "add" ? "+ " : line.type === "del" ? "- " : "  ";
			diff.append(el("div", { class: cls, text: prefix + line.text }));
		}
		return el("div", { class: "stack" },
			el("p", { class: "muted", text: t("Changes against the saved policy.") }),
			diff,
		);
	}

	function paint() {
		for (const node of tabButtons) node.classList.toggle("active", node.dataset.tab === state.tab);
		body.replaceChildren(renderTab());
	}

	const save = state.readOnly ? null : button(t("Save policy"), {
		role: "filled",
		onClick: async () => {
			try {
				await api("/policy", { method: "PUT", body: { text: state.buffer } });
				state.saved = state.buffer;
				errorLine.hidden = true;
				snack(t("Policy saved."));
				if (state.tab === "preview") paint();
			} catch (err) {
				errorLine.hidden = false;
				errorLine.textContent = err.message;
			}
		},
	});
	const reload = button(t("Reload"), {
		role: "tonal",
		iconName: "refresh",
		onClick: () => state.app.refresh(),
	});
	const hint = el("span", {
		class: "hint",
		text: state.readOnly
			? t("Read-only: your role can view the policy but not change it.")
			: t("Saving runs headscale policy check, then policy set. Both work only when headscale uses database policy mode. Structured edits drop comments and trailing commas."),
	});

	paint();
	return el("div", { class: "stack" },
		head,
		el("div", { class: "card" },
			el("div", { class: "card-head" },
				el("h3", { text: t("Policy (HuJSON)") }),
				el("div", { class: "right" }, reload, save),
			),
			el("div", { class: "card-body stack" }, tabBar, errorLine, body, hint),
		),
	);
}

