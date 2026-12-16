"use strict";

const deviceTable = document.querySelector("[data-device-table]");
const devicePollStatus = document.getElementById("device-poll-status");
const modes = {enabled: "已启用", suspended: "本次已停用", unknown: "尚未同步"};
const phases = {NotReady: "待就绪", Counting: "计时中", StartingQuiz: "正在锁屏", Locked: "答题中", Restoring: "正在恢复", Exempt: "已停用", Password: "管理密码验证", Recovering: "正在恢复本轮"};
const syncStates = {offline: "离线缓存", syncing: "增量更新中", up_to_date: "已同步", error: "更新待重试", license_required: "未授权，暂停更新"};
let devicePolling = false;

function field(parent, name, tag = "span") {
    const node = document.createElement(tag);
    node.setAttribute(`data-device-${name}`, "");
    parent.appendChild(node);
    return node;
}

function createDeviceRow(device) {
    deviceTable.querySelector("[data-device-empty]")?.remove();
    const row = document.createElement("tr");
    row.dataset.deviceId = device.id;
    const labels = ["设备与连接", "实际／期望状态", "选题策略", "本地题库与作答", "最近同步（北京时间）"];
    const cells = labels.map(label => {
        const cell = document.createElement("td");
        cell.dataset.label = label;
        row.appendChild(cell);
        return cell;
    });
    const name = field(cells[0], "name", "a");
    name.href = `/devices/${encodeURIComponent(device.id)}`;
    cells[0].appendChild(document.createElement("br"));
    field(cells[0], "online").className = "tag";
    field(cells[0], "license", "p").className = "form-note";
    field(cells[0], "version", "p").className = "form-note wrap-cell";
    field(cells[0], "password", "small");
    field(cells[1], "actual");
    cells[1].appendChild(document.createElement("br"));
    field(cells[1], "desired", "small");
    cells[1].appendChild(document.createElement("br"));
    field(cells[1], "phase", "small");
    field(cells[2], "policy");
    field(cells[3], "bank");
    cells[3].appendChild(document.createElement("br"));
    field(cells[3], "pending", "small");
    field(cells[3], "error", "p").className = "form-note wrap-cell";
    cells[4].setAttribute("data-device-seen", "");
    deviceTable.appendChild(row);
    return row;
}

function updateDevice(device) {
    const row = [...deviceTable.querySelectorAll("[data-device-id]")].find(item => item.dataset.deviceId === device.id) || createDeviceRow(device);
    const set = (name, value) => { row.querySelector(`[data-device-${name}]`).textContent = value; };
    set("name", `${device.name} →`);
    set("online", device.online ? "在线" : device.lastSeen ? "离线" : "尚未连接");
    set("password", device.passwordReady ? "" : " 本地管理密码尚未就绪");
    const updateStates = {idle: "暂无更新", available: "发现新版本", downloading: "正在下载", ready: "等待桌面恢复", installing: "正在安装", succeeded: "更新成功", error: "更新失败，可重试"};
    const update = device.client?.update;
    set("version", device.client ? `客户端 ${device.client.version}${update ? " · " + (updateStates[update.state] || "待确认") + (update.targetVersion ? " → " + update.targetVersion : "") + (update.error ? " · " + update.error : "") : ""}` : "");
    const entitlement = device.license;
    const terms = {month_1: "1个月", month_6: "半年", year_1: "1年", perpetual: "永久"};
    set("license", entitlement ? `${entitlement.label}${entitlement.authorized ? " · " + terms[entitlement.term] : ""}${entitlement.expiresAt ? " · " + new Date(entitlement.expiresAt).toLocaleDateString("zh-CN", {timeZone: "Asia/Shanghai"}) : ""}` : "未授权");
    set("actual", modes[device.actualMode] || "待确认");
    set("desired", `期望：${modes[device.desiredMode] || "待确认"}`);
    set("phase", device.phase === "Locked" && device.client?.lockOnly ? "无题锁屏" : phases[device.phase] || "待确认");
    const policyState = device.client?.settingsSource === "local" ? "使用本机设置" : device.appliedPolicyVersion === device.policyVersion ? "已生效" : device.receivedPolicyVersion === device.policyVersion ? "已接收，下一周期生效" : "待同步";
    set("policy", `版本 ${device.policyVersion} · ${policyState}`);
    set("bank", device.client ? `${device.client.questionCount} 道 · ${syncStates[device.client.syncState] || "待确认"}` : "尚未上报本地题库");
    set("pending", device.client ? `每轮 ${device.client.intervalSeconds} 秒 · 待补报 ${device.client.pendingAnswers} 次` : "");
    set("error", device.client?.lastError || "");
    set("seen", device.lastSeen ? new Date(device.lastSeen).toLocaleString("zh-CN", {timeZone: "Asia/Shanghai", hour12: false}) : "尚未同步");
}

async function refreshDevices() {
    if (devicePolling || document.hidden) return;
    devicePolling = true;
    try {
        const response = await fetch("/api/admin/devices", {cache: "no-store"});
        if (!response.ok) throw new Error("状态暂不可用，显示最后已知信息");
        const devices = await response.json();
        devices.forEach(updateDevice);
        devicePollStatus.textContent = "";
    } catch {
        devicePollStatus.textContent = "状态暂不可用，显示最后已知信息";
        deviceTable.querySelectorAll("[data-device-online]").forEach(node => { node.textContent = "状态待确认"; });
    } finally { devicePolling = false; }
}

setInterval(refreshDevices, 5000);
document.addEventListener("visibilitychange", () => { if (!document.hidden) refreshDevices(); });
