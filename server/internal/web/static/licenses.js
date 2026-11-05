"use strict";

document.querySelectorAll("[data-copy-license]").forEach(button => {
    button.addEventListener("click", async () => {
        const input = document.getElementById(button.dataset.copyLicense);
        const status = button.parentElement.querySelector("[data-copy-status]");
        try {
            await navigator.clipboard.writeText(input.value);
            status.textContent = "已复制";
        } catch {
            input.focus();
            input.select();
            status.textContent = "已选中，请按 Ctrl+C 复制";
        }
    });
});
