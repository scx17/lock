"use strict";

function bindUpload(id, maximum, hint) {
const updateForm = document.getElementById(id);
const uploadStatus = document.getElementById(id + "-status");
updateForm.addEventListener("submit", event => {
    event.preventDefault();
    const file = updateForm.elements.package.files[0];
    if (!file || file.size > maximum) {
        uploadStatus.textContent = hint;
        return;
    }
    const button = updateForm.querySelector("button[type=submit]");
    button.disabled = true;
    uploadStatus.textContent = "正在上传，请保持页面打开…";
    const request = new XMLHttpRequest();
    request.open("POST", updateForm.action);
    request.timeout = 15 * 60 * 1000;
    request.setRequestHeader("X-CSRF-Token", updateForm.elements["gorilla.csrf.Token"].value);
    request.upload.onprogress = progress => {
        if (progress.lengthComputable) uploadStatus.textContent = progress.loaded === progress.total ? "上传完成，正在校验并发布…" : `正在上传 ${Math.floor(progress.loaded / progress.total * 100)}%…`;
    };
    request.onload = () => {
        button.disabled = false;
        if (request.status === 200) { window.location.reload(); return; }
        let message;
        try { message = JSON.parse(request.responseText).error; } catch { }
        uploadStatus.textContent = message || "上传失败，请刷新页面并重试。";
    };
    request.onerror = request.ontimeout = () => {
        button.disabled = false;
        uploadStatus.textContent = "连接中断，请先刷新发布记录确认结果，再决定是否重试。";
    };
    request.send(new FormData(updateForm));
});

}
bindUpload("client-update-upload", 512 * 1024 * 1024, "请选择不超过512MiB的ZIP安装包。");
bindUpload("android-update-upload", 128 * 1024 * 1024, "请选择不超过128MiB的APK安装包。");
