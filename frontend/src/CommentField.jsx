import {useEffect, useRef, useState} from "react";

export function CommentField({maxLength, defaultValue = ""}) {
  const field = useRef(null);
  const [limitReached, setLimitReached] = useState(false);

  useEffect(() => {
    const comment = field.current;
    let selection;
    let composing = false;

    function rememberSelection() {
      selection = {
        prefix: comment.value.slice(0, comment.selectionStart),
        suffix: comment.value.slice(comment.selectionEnd),
      };
    }

    function enforceLimit() {
      const previousSelection = selection;
      selection = undefined;
      const value = comment.value;
      const characters = Array.from(value);
      const tooLong = characters.length > maxLength;
      setLimitReached(tooLong);
      if (!tooLong) return;

      if (previousSelection) {
        const {prefix, suffix} = previousSelection;
        const end = value.length - suffix.length;
        if (end >= prefix.length && value.startsWith(prefix) && value.endsWith(suffix)) {
          // Trim only the insertion so existing text on either side keeps its place.
          const remaining = maxLength - Array.from(prefix + suffix).length;
          const insertion = Array.from(value.slice(prefix.length, end)).slice(0, Math.max(0, remaining));
          comment.setRangeText(insertion.join(""), prefix.length, end, "end");
          return;
        }
      }
      comment.value = characters.slice(0, maxLength).join("");
    }

    function beforeInput(event) {
      if (!composing && !event.isComposing) rememberSelection();
    }

    function input(event) {
      if (!composing && !event.isComposing) enforceLimit();
    }

    function startComposition() {
      composing = true;
      rememberSelection();
    }

    function endComposition() {
      composing = false;
      enforceLimit();
    }

    comment.addEventListener("beforeinput", beforeInput);
    comment.addEventListener("input", input);
    comment.addEventListener("compositionstart", startComposition);
    comment.addEventListener("compositionend", endComposition);
    return () => {
      comment.removeEventListener("beforeinput", beforeInput);
      comment.removeEventListener("input", input);
      comment.removeEventListener("compositionstart", startComposition);
      comment.removeEventListener("compositionend", endComposition);
    };
  }, [maxLength]);

  return (
    <>
      <label htmlFor="comment">Комментарий <span>Необязательно</span></label>
      <textarea
        ref={field}
        defaultValue={defaultValue}
        id="comment"
        name="comment"
        rows={2}
        aria-describedby="comment-limit"
        placeholder="Например, разлили воду у входа"
      />
      <p id="comment-limit" className="field-error" role="status" aria-atomic="true">
        {limitReached ? `Достигнут лимит в ${maxLength} символов.` : ""}
      </p>
    </>
  );
}
