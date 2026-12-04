"use strict";

function limitCommentInput(comment, message) {
  const limit = Number(comment.dataset.maxLength);
  let edit;

  function rememberSelection() {
    edit = {
      prefix: comment.value.slice(0, comment.selectionStart),
      suffix: comment.value.slice(comment.selectionEnd),
    };
  }

  function enforceLimit() {
    const selection = edit;
    edit = undefined;
    const value = comment.value;
    const characters = Array.from(value);
    if (characters.length <= limit) {
      message.textContent = "";
      return;
    }
    if (!message.textContent) message.textContent = `Достигнут лимит в ${limit} символов.`;

    if (selection) {
      const {prefix, suffix} = selection;
      const end = value.length - suffix.length;
      if (end >= prefix.length && value.startsWith(prefix) && value.endsWith(suffix)) {
        // Only trim the new text when inserting or pasting inside a comment.
        const remaining = Math.max(0, limit - Array.from(prefix + suffix).length);
        const insertion = Array.from(value.slice(prefix.length, end)).slice(0, remaining).join("");
        comment.setRangeText(insertion, prefix.length, end, "end");
        return;
      }
    }
    comment.value = characters.slice(0, limit).join("");
  }

  comment.addEventListener("compositionstart", rememberSelection);
  comment.addEventListener("compositionend", enforceLimit);
  comment.addEventListener("beforeinput", (event) => {
    if (!event.isComposing) rememberSelection();
  });
  comment.addEventListener("input", (event) => {
    if (!event.isComposing) enforceLimit();
  });
}

const form = document.querySelector("form[data-key]");
if (form) {
  const button = form.querySelector("button");
  const fields = form.querySelector("fieldset");
  const comment = form.querySelector("textarea");
  const feedback = form.querySelector(".feedback");
  const confirmation = document.querySelector(".confirmation");
  let payload;
  let sending = false;
  button.disabled = false;

  limitCommentInput(comment, form.querySelector("#comment-limit"));

  form.addEventListener("submit", async (event) => {
    event.preventDefault();
    if (sending || button.disabled) return;

    if (!payload) {
      const data = new FormData(form);
      payload = {};
      if (data.get("problem_type")) payload.problem_type = data.get("problem_type");
      if (data.get("comment")) payload.comment = data.get("comment");
    }

    sending = true;
    fields.disabled = true;
    button.disabled = true;
    button.textContent = "Отправляем…";
    feedback.textContent = "";
    let retryAfter = 0;
    let finished = false;

    try {
      const response = await fetch(form.action, {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          "Idempotency-Key": form.dataset.key,
        },
        body: JSON.stringify(payload),
      });
      if (response.status === 200 || response.status === 201) {
        finished = true;
        form.hidden = true;
        confirmation.hidden = false;
        document.title = "Заявка зарегистрирована | CleanOps";
        confirmation.focus();
        return;
      }

      const problem = await response.json();
      feedback.textContent = problem.message || "Не удалось отправить заявку. Попробуйте ещё раз.";
      if (response.status === 400 || response.status === 415) {
        payload = undefined;
        fields.disabled = false;
      }
      if (response.status === 404 || response.status === 409) finished = true;
      if (response.status === 429) {
        retryAfter = Number(response.headers.get("Retry-After")) || 0;
      }
    } catch {
      feedback.textContent = "Связь прервалась. Попробуйте отправить заявку ещё раз.";
    } finally {
      sending = false;
      button.textContent = finished ? "Отправить заявку" : "Повторить отправку";
      if (!finished) {
        if (retryAfter > 0) {
          window.setTimeout(() => { button.disabled = false; }, retryAfter * 1000);
        } else {
          button.disabled = false;
        }
      }
    }
  });
}
