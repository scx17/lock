"use strict";

const policyForm = document.getElementById("policy-form");
const scopes = document.getElementById("scope-list");

function updateScopes() {
    const groups = [...scopes.querySelectorAll(".scope")];
    policyForm.elements.scopeCount.value = groups.length;
    groups.forEach((group, index) => {
        group.querySelector("legend").textContent = `选题范围 ${index + 1}`;
        group.querySelectorAll("[data-field]").forEach(input => {
            input.name = `${input.dataset.field}_${index}`;
        });
        const mode = group.querySelector('[data-field="lessonMode"]').value;
        for (const [selector, hidden] of [[".lesson-from", mode === "none"], [".lesson-to", mode !== "range"]]) {
            const label = group.querySelector(selector);
            label.hidden = hidden;
            label.querySelector("select").disabled = hidden;
        }
        group.querySelector(".remove-scope").disabled = groups.length === 1;
    });
    document.getElementById("add-scope").disabled = groups.length >= 20;
}

document.getElementById("add-scope").addEventListener("click", () => {
    if (scopes.children.length >= 20) return;
    const group = scopes.firstElementChild.cloneNode(true);
    group.querySelectorAll("input").forEach(input => { input.checked = false; });
    group.querySelectorAll("select").forEach(select => {
        [...select.options].forEach((option, i) => { option.selected = i === 0; });
    });
    scopes.appendChild(group);
    updateScopes();
    group.querySelector("select").focus();
});
scopes.addEventListener("click", event => {
    if (event.target.matches(".remove-scope") && scopes.children.length > 1) {
        event.target.closest(".scope").remove();
        updateScopes();
    }
});
scopes.addEventListener("change", updateScopes);
updateScopes();
