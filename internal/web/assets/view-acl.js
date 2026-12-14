// The Access control page edits headscale's HuJSON policy. Headscale accepts
// writes only in database policy mode; in file mode the page stays read-only
// and says why.
import { el, button, snack } from "./dom.js";
import { t } from "./i18n.js";
import { api } from "./api.js";
import { pageHead, textArea, note } from "./ui.js";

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

	const area = textArea({ value: policy.text, rows: 24 });
	const hint = el("span", { class: "hint", text: t("Saving runs headscale policy check, then policy set. Both work only when headscale uses database policy mode.") });
	const save = button(t("Save policy"), {
		role: "filled",
		onClick: async () => {
			try {
				await api("/policy", { method: "PUT", body: { text: area.value } });
				snack(t("Policy saved."));
				await app.refresh();
			} catch (err) {
				hint.className = "hint error";
				hint.textContent = err.message;
			}
		},
	});
	const reload = button(t("Reload"), {
		role: "tonal",
		iconName: "refresh",
		onClick: () => app.refresh(),
	});

	return el("div", { class: "stack" },
		head,
		el("div", { class: "card" },
			el("div", { class: "card-head" },
				el("h3", { text: t("Policy (HuJSON)") }),
				el("div", { class: "right" }, reload),
			),
			el("div", { class: "card-body stack" }, hint, area, el("div", { class: "row-actions" }, save)),
		),
	);
}
