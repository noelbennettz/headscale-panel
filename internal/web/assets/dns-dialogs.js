// The add/edit/delete flows for the DNS extra records file.
import { el, button, dialog, confirm, snack } from "./dom.js";
import { t } from "./i18n.js";
import { api } from "./api.js";
import { field, textInput, select } from "./ui.js";

export function saveRecords(records) {
	return api("/dns/records", { method: "PUT", body: { records } });
}

export function recordDialog(app, status, index) {
	const existing = index >= 0 ? status.records[index] : null;
	const nameInput = textInput({ value: existing ? existing.name : "", placeholder: "grafana.example.com" });
	const typeSelect = select([
		{ value: "A", label: "A" },
		{ value: "AAAA", label: "AAAA" },
	], existing ? existing.type : "A");
	const valueInput = textInput({ value: existing ? existing.value : "", placeholder: "100.64.0.3" });
	const error = el("span", { class: "hint error" });
	error.hidden = true;
	let handle;
	handle = dialog({
		title: existing ? t("Edit record") : t("Add record"),
		body: el("div", { class: "stack" },
			field(t("Domain"), nameInput, t("A fully qualified domain name, e.g. grafana.example.com.")),
			field(t("Type"), typeSelect),
			field(t("Value"), valueInput, t("IPv4 for A, IPv6 for AAAA.")),
			error,
		),
		actions: [
			button(t("Cancel"), { role: "tonal", onClick: () => handle.close() }),
			button(t("Save"), {
				role: "filled",
				onClick: async () => {
					const record = {
						name: nameInput.value.trim(),
						type: typeSelect.value,
						value: valueInput.value.trim(),
					};
					const records = [...status.records];
					if (index >= 0) records[index] = record;
					else records.push(record);
					try {
						await saveRecords(records);
						handle.close();
						snack(t("Record saved."));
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

export async function deleteRecord(app, status, index) {
	const record = status.records[index];
	const ok = await confirm(t("Delete record {{.Name}}?", { Name: record.name }),
		t("The record is removed from the extra records file."), { ok: t("Delete") });
	if (!ok) return;
	const records = status.records.filter((_, i) => i !== index);
	try {
		await saveRecords(records);
		snack(t("Record deleted."));
		await app.refresh();
	} catch (err) {
		snack(err.message, { bad: true });
	}
}
