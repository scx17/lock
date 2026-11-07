"use strict";

const quiz = document.getElementById("quiz");
const answerForm = document.getElementById("answer-form");
const answerFields = document.getElementById("answers");
const submit = document.getElementById("submit-answer");
const status = document.getElementById("status");
const retry = document.getElementById("retry-load");
let current;
let pending;
let busy = false;

async function request(path, body) {
    const response = await fetch(path, {
        method: body ? "POST" : "GET",
        headers: {"Authorization": `Bearer ${quiz.dataset.token}`, "Content-Type": "application/json"},
        body: body ? JSON.stringify(body) : undefined,
        cache: "no-store"
    });
    const data = await response.json();
    if (!response.ok) {
        const error = new Error(data.error || "本轮暂时无法读取，请重试或使用管理恢复入口。");
        error.status = response.status;
        throw error;
    }
    return data;
}

function formatRemain(seconds) {
    const total = Math.max(0, seconds | 0);
    const minutes = Math.floor(total / 60);
    const rest = total % 60;
    return minutes + ":" + (rest < 10 ? "0" : "") + rest;
}

function applyHold(view) {
    const hold = document.getElementById("hold");
    if (view.holdSeconds == null) {
        hold.hidden = true;
        hold.classList.remove("rest");
        return;
    }
    if (view.lockOnly) {
        hold.hidden = false;
        hold.classList.add("rest");
        hold.textContent = view.holdSeconds > 0 ? formatRemain(view.holdSeconds) : "正在解锁";
        return;
    }
    hold.classList.remove("rest");
    document.getElementById("quiz-instructions").textContent = "每次作答锁定 30 秒。答错立刻换下一题并重新计时，答对也要等这 30 秒走完才解锁。";
    if (view.passed) {
        hold.hidden = true;
        return;
    }
    hold.hidden = false;
    hold.textContent = view.correct
        ? (view.holdSeconds > 0 ? `还需 ${view.holdSeconds} 秒解锁` : "正在解锁")
        : (view.holdSeconds > 0 ? `剩余 ${view.holdSeconds} 秒` : "时间已到");
}

function show(view, wrong = false) {
    current = view;
    pending = undefined;
    answerFields.replaceChildren();
    retry.hidden = true;
    answerForm.hidden = view.passed || view.lockOnly || view.correct;
    applyHold(view);
    if (view.lockOnly) {
        const resting = view.holdSeconds != null;
        document.querySelector("#quiz .eyebrow").textContent = resting ? "休息锁屏" : "答题之后，继续探索";
        document.querySelector("#quiz h1").textContent = resting ? "休息一下" : "本设备已锁定";
        document.title = resting ? "休息锁屏" : "答题时间 · 答题锁屏";
        document.getElementById("quiz-instructions").textContent = resting
            ? "没有题目。计时结束自动解锁，也可以用管理密码或后台解锁。"
            : "本轮不出题，请使用管理密码或由后台解锁。";
        document.getElementById("prompt").textContent = resting ? "休息中，时间到会自动回到桌面。" : "请使用管理密码或由后台解锁";
        status.textContent = view.message;
        submit.disabled = true;
        return;
    }
    if (view.passed) {
        document.getElementById("prompt").textContent = "回答正确！";
        status.textContent = "本轮已通过，请等待设备确认并恢复桌面。";
        return;
    }
    if (view.correct) {
        document.getElementById("prompt").textContent = "回答正确！";
        status.textContent = "倒计时结束后解锁。";
        return;
    }
    const question = view.question;
    document.getElementById("prompt").textContent = question.prompt;
    const legend = document.createElement("legend");
    legend.textContent = "你的答案";
    answerFields.appendChild(legend);
    if (question.kind === "short_text") {
        for (let i = 0; i < question.blankCount; i++) {
            const label = document.createElement("label");
            label.textContent = `第 ${i + 1} 空`;
            const input = document.createElement("input");
            input.name = "blank";
            input.type = "text";
            input.maxLength = 2000;
            input.required = true;
            input.autocomplete = "off";
            label.appendChild(input);
            answerFields.appendChild(label);
        }
    } else {
        for (const option of question.options) {
            const label = document.createElement("label");
            label.className = "choice";
            const input = document.createElement("input");
            input.type = question.kind === "multiple_choice" ? "checkbox" : "radio";
            input.name = "choice";
            input.value = option.id;
            const text = document.createElement("span");
            text.textContent = `${option.id}. ${option.text}`;
            label.append(input, text);
            answerFields.appendChild(label);
        }
    }
    if (typeof renderMathInElement === "function") {
        renderMathInElement(document.querySelector(".quiz-card"), {
            delimiters: [{left: "$$", right: "$$", display: true}, {left: "$", right: "$", display: false}, {left: "\\(", right: "\\)", display: false}, {left: "\\[", right: "\\]", display: true}],
            throwOnError: false,
            trust: false,
            maxExpand: 1000,
            maxSize: 20
        });
    }
    status.textContent = wrong ? "这题还不对，已换一道题，再试一次。" : "请选择或输入答案。";
    submit.disabled = false;
}

async function load() {
    try { show(await request("/api/quiz/current")); }
    catch (error) { status.textContent = error.message; submit.disabled = true; retry.hidden = false; }
}

answerForm.addEventListener("submit", async event => {
    event.preventDefault();
    if (busy || !current) return;
    if (!pending) {
        const choices = [...answerFields.querySelectorAll('input[name="choice"]:checked')].map(input => input.value);
        const blanks = [...answerFields.querySelectorAll('input[name="blank"]')].map(input => input.value);
        if (!choices.length && !blanks.length) { status.textContent = "请先选择答案。"; return; }
        pending = {requestId: crypto.randomUUID(), assignmentId: current.assignmentId, choiceIds: choices, blanks};
    }
    busy = true;
    submit.disabled = true;
    try { show(await request("/api/quiz/answers", pending), true); }
    catch (error) {
        status.textContent = `${error.message} 可重试同一提交，或重新加载当前题。`;
        if (error.status === 409 || error.status === 404) { pending = undefined; }
        retry.hidden = false;
    } finally { busy = false; submit.disabled = !current || current.passed || current.correct || current.lockOnly; }
});
retry.addEventListener("click", load);
load();
setInterval(async () => {
    if (busy || !current || current.passed) return;
    if (current.lockOnly && current.holdSeconds == null) return;
    try {
        const view = await request("/api/quiz/current");
        if (view.lockOnly && view.holdSeconds != null) {
            current = view;
            applyHold(view);
            status.textContent = view.message || "";
            return;
        }
        if (current.lockOnly) return;
        if ((current.assignmentId && view.assignmentId === current.assignmentId && !view.correct && !view.passed) || (current.correct && view.correct && !view.passed)) {
            current.holdSeconds = view.holdSeconds;
            applyHold(view);
            return;
        }
        if (view.correct || view.passed || view.assignmentId !== current.assignmentId) show(view);
    } catch { /* 保持当前题面，提交时再报告错误。 */ }
}, 500);

if (quiz.dataset.offlineClient === "true") {
    const updateClientInfo = async () => {
        try {
            const response = await fetch("/api/client/info", {cache: "no-store"});
            if (!response.ok) return;
            const info = await response.json();
            const resting = current && current.lockOnly && current.holdSeconds != null;
            document.getElementById("client-info").textContent = resting
                ? `${info.connected ? "已连接服务器" : "离线运行"} · ${info.licenseLabel || "未授权"} · 休息 10 分钟`
                : `${info.connected ? "已连接服务器" : "离线运行"} · ${info.licenseLabel || "未授权"} · 本地题库 ${info.questionCount} 道 · 每轮 ${info.intervalSeconds} 秒`;
        } catch { }
    };
    updateClientInfo();
    setInterval(updateClientInfo, 5000);
}
