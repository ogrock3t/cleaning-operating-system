import {useEffect, useRef, useState} from "react";
import {request} from "./staffApi";
import styles from "./staff.module.css";

const preference = "cleanops.push.user";
const supported = () => window.isSecureContext && "serviceWorker" in navigator && "PushManager" in window && "Notification" in window;
const isIOS = () => /iPad|iPhone|iPod/.test(navigator.userAgent) || navigator.platform === "MacIntel" && navigator.maxTouchPoints > 1;
const installed = () => window.matchMedia("(display-mode: standalone)").matches || navigator.standalone;
function keyBytes(key) {return Uint8Array.from(atob(key.replace(/-/g, "+").replace(/_/g, "/")), c => c.charCodeAt(0));}
function sameKey(subscription, publicKey) {
  const actual = subscription.options.applicationServerKey;
  if (!actual) return false;
  const left = new Uint8Array(actual), right = keyBytes(publicKey);
  return left.length === right.length && left.every((v, i) => v === right[i]);
}
function preferenceFor(user) {try {return localStorage.getItem(preference) === user;} catch {return false;}}
function savePreference(user) {try {if (user) localStorage.setItem(preference, user); else localStorage.removeItem(preference);} catch {}}
async function save(subscription, csrf) {
  const {endpoint, keys} = subscription.toJSON();
  await request("/worker/push/subscriptions", {method: "PUT", data: {endpoint, keys}, csrf});
}
export function PushSettings({session}) {
  const [config, setConfig] = useState(null);
  const [enabled, setEnabled] = useState(false);
  const [pending, setPending] = useState(false);
  const [notice, setNotice] = useState("");
  const [error, setError] = useState("");
  const [blocked, setBlocked] = useState(() => "Notification" in window && Notification.permission === "denied");
  const helpKey = `cleanops.push.help.${session.user.id}`;
  const [showHelp, setShowHelp] = useState(() => {
    try {return sessionStorage.getItem(helpKey) === "open";} catch {return false;}
  });
  const alive = useRef(true);
  const canUse = supported();
  const needInstall = isIOS() && !installed();
  useEffect(() => {
    try {
      if (showHelp) sessionStorage.setItem(helpKey, "open");
      else sessionStorage.removeItem(helpKey);
    } catch {}
  }, [helpKey, showHelp]);
  useEffect(() => {
    alive.current = true;
    return () => {alive.current = false;};
  }, []);
  useEffect(() => {
    let disposed = false;
    let syncing = false;
    async function syncSubscription() {
      if (syncing || pending || !supported() || needInstall) return;
      syncing = true;
      try {
        const permission = Notification.permission;
        setBlocked(permission === "denied");
        if (permission !== "granted") setEnabled(false);
        const config = await request("/worker/push/config");
        if (disposed) return;
        setConfig(config);
        if (Notification.permission !== "granted" || !preferenceFor(session.user.id)) {
          setEnabled(false);
          return;
        }
        const registration = await navigator.serviceWorker.register("/push-sw.js", {scope: "/"});
        const subscription = await registration.pushManager.getSubscription();
        if (disposed) return;
        if (!subscription || !sameKey(subscription, config.public_key)) {
          setEnabled(false);
          return;
        }
        await save(subscription, session.csrf_token);
        if (!disposed) {
          const granted = Notification.permission === "granted";
          setBlocked(Notification.permission === "denied");
          setEnabled(granted);
          setError("");
        }
      } catch {
        if (!disposed) setError("Не удалось проверить уведомления. Обновите страницу и попробуйте ещё раз.");
      } finally {syncing = false;}
    }
    function checkVisible() {if (document.visibilityState === "visible") void syncSubscription();}
    void syncSubscription();
    window.addEventListener("focus", syncSubscription);
    document.addEventListener("visibilitychange", checkVisible);
    return () => {
      disposed = true;
      window.removeEventListener("focus", syncSubscription);
      document.removeEventListener("visibilitychange", checkVisible);
    };
  }, [session.user.id, session.csrf_token, needInstall, pending]);

  async function enable() {
    setError(""); setNotice(""); setPending(true);
    try {
      // Permission must be requested directly from the user's tap, especially on iOS.
      const permission = await Notification.requestPermission();
      setBlocked(permission === "denied");
      if (permission === "denied") setShowHelp(true);
      if (permission !== "granted") throw new Error(permission === "denied" ? "Уведомления заблокированы. Разрешите их для CleanOps в настройках браузера или телефона." : "Разрешение не получено. Нажмите «Включить уведомления», когда будете готовы.");
      const registration = await navigator.serviceWorker.register("/push-sw.js", {scope: "/"});
      await navigator.serviceWorker.ready;
      let sub = await registration.pushManager.getSubscription();
      if (sub && !sameKey(sub, config.public_key)) {await sub.unsubscribe(); sub = null;}
      if (!sub) sub = await registration.pushManager.subscribe({userVisibleOnly: true, applicationServerKey: keyBytes(config.public_key)});
      await save(sub, session.csrf_token);
      savePreference(session.user.id); setEnabled(true); setShowHelp(false); setNotice("Уведомления включены на этом устройстве.");
    } catch (e) {setError(e.message || "Не удалось включить уведомления. Проверьте настройки браузера.");}
    finally {setPending(false);}
  }
  async function disable() {
    setPending(true); setError(""); setNotice("");
    try {
      const registration = await navigator.serviceWorker.getRegistration("/worker");
      const sub = await registration?.pushManager.getSubscription();
      if (sub) {await request("/worker/push/subscriptions", {method: "DELETE", data: {endpoint: sub.endpoint}, csrf: session.csrf_token}); await sub.unsubscribe();}
      savePreference(null); setEnabled(false); setNotice("Уведомления отключены на этом устройстве.");
    } catch (e) {setError(e.message || "Не удалось отключить уведомления.");}
    finally {setPending(false);}
  }
  async function test() {
    setPending(true); setError(""); setNotice("");
    try {
      const registration = await navigator.serviceWorker.getRegistration("/worker");
      const sub = await registration?.pushManager.getSubscription();
      if (!sub) throw new Error("Включите уведомления заново.");
      const receipt = await request("/worker/push/test", {method: "POST", data: {endpoint: sub.endpoint}, csrf: session.csrf_token});
      setNotice("Тестовый пуш в очереди на отправку…");
      for (let i = 0; i < 10; i++) {
        await new Promise(resolve => setTimeout(resolve, 1500));
        if (!alive.current) return;
        const result = await request(`/worker/push/deliveries/${receipt.id}`);
        if (result.state === "SENT") {setNotice("Тестовое уведомление отправлено. Если оно не появилось, проверьте настройки уведомлений браузера и устройства."); return;}
        if (["FAILED", "CANCELLED"].includes(result.state)) throw new Error("Не удалось доставить тестовый пуш. Отключите и включите уведомления заново.");
      }
      setNotice("Отправка задерживается. Пуш будет повторён автоматически, пока действует срок доставки.");
    } catch (e) {setError(e.message || "Не удалось отправить тестовый пуш.");}
    finally {if (alive.current) setPending(false);}
  }
  let hint = "Сообщим о новых задачах вашего корпуса, даже если кабинет закрыт.";
  if (!window.isSecureContext) hint = "Для уведомлений откройте CleanOps по HTTPS. На компьютере также поддерживается localhost.";
  else if (needInstall) hint = "На iPhone или iPad добавьте CleanOps на экран «Домой» через меню «Поделиться» в Safari. Откройте приложение с экрана «Домой» и включите уведомления. Нужна iOS или iPadOS 16.4 и новее.";
  else if (!canUse) hint = "Этот браузер не поддерживает веб-пуши. Откройте сайт в браузере с поддержкой уведомлений.";
  return <section className={styles.pushPanel} aria-labelledby="push-title">
    <div className={styles.pushHeading}>
      <span className={styles.pushIcon} aria-hidden="true"><PushIcon name="bell"/></span>
      <div className={styles.pushCopy}><h2 id="push-title">Уведомления о задачах</h2><p>{hint}</p></div>
      <span className={`${styles.pushBadge} ${enabled ? styles.pushEnabled : styles.pushDisabled}`}>
        {enabled && <PushIcon name="check"/>}{enabled ? "Включены" : "Не включены"}
      </span>
    </div>
    {canUse && !needInstall && <div className={styles.pushFooter}>
      <span className={styles.pushCaption}>{blocked ? "Разрешите уведомления в настройках устройства или браузера" : enabled ? "На этом устройстве · во время доступной смены" : "Включите на устройстве, с которым работаете"}</span>
      <div className={styles.pushActions}>
        {blocked ? <button type="button" className={styles.primary} aria-expanded={showHelp} aria-controls="push-permission-help"
          onClick={() => setShowHelp(value => !value)}><PushIcon name="info"/>Как разрешить уведомления</button> : enabled ? <>
          <button type="button" className={`${styles.secondary} ${styles.pushTest}`} disabled={pending} onClick={test}>
            <PushIcon name="send"/>{pending ? "Подождите…" : "Проверить уведомления"}
          </button>
          <button type="button" className={`${styles.secondary} ${styles.pushOff}`} disabled={pending} onClick={disable}>Отключить</button>
        </> : <button type="button" className={styles.primary} disabled={pending || !config} onClick={enable}>
          <PushIcon name="bell"/>{pending ? "Подключаем…" : "Включить уведомления"}
        </button>}
        {!blocked && !enabled && <button type="button" className={styles.secondary} aria-expanded={showHelp} aria-controls="push-permission-help"
          onClick={() => setShowHelp(value => !value)}>Как разрешить уведомления</button>}
      </div>
    </div>}
    {showHelp && <PermissionHelp/>}
    {notice && <p className={styles.pushNotice} role="status"><PushIcon name="info"/><span>{notice}</span></p>}
    {error && <p className={styles.pushError} role="alert"><PushIcon name="info"/><span>{error}</span></p>}
  </section>;
}

function PermissionHelp() {
  const android = /Android/i.test(navigator.userAgent);
  return <div id="push-permission-help" className={styles.pushHelp}>
    <h3>Разрешите уведомления для CleanOps</h3>
    {android ? <>
      <p>Если CleanOps установлен на телефоне:</p>
      <ol><li>Зажмите иконку CleanOps на экране «Домой».</li><li>Откройте «О приложении» или значок ⓘ.</li><li>Выберите «Уведомления» и включите их.</li></ol>
      <p><strong>В Яндекс Браузере:</strong></p>
      <ol>
        <li>Откройте меню браузера → «Настройки».</li>
        <li>Выберите «Уведомления» → «Уведомления от сайтов».</li>
        <li>В списке «Заблокированы» найдите <strong>{window.location.hostname}</strong> и выберите «Разрешить». Если общий переключатель уведомлений выключен, включите его.</li>
      </ol>
      <p>Это путь для приложения «Яндекс Браузер». В приложении «Яндекс» меню может отличаться. <a href="https://yandex.ru/support/browser-mobile-android-phone/ru/personal-settings/notifications" target="_blank" rel="noreferrer">Справка Яндекс Браузера</a>.</p>
      <p><strong>В других браузерах:</strong></p>
      <ol>
        <li>Откройте настройки браузера, которым пользуетесь.</li>
        <li>Найдите разрешения сайтов. Раздел может называться «Настройки сайтов», «Разрешения сайтов» или находиться в настройках конфиденциальности.</li>
        <li>Найдите <strong>{window.location.hostname}</strong> и разрешите для него уведомления.</li>
      </ol>
      <p>В некоторых браузерах разрешения сайта открываются через значок рядом с адресом → «Разрешения» или «Настройки сайта». Названия пунктов могут отличаться.</p>
      <p>Если уведомления запрещены самому браузеру: настройки телефона → «Приложения» → ваш браузер → «Уведомления».</p>
    </> : isIOS() ? <ol>
      <li>Откройте настройки iPhone → «Приложения».</li>
      <li>Найдите CleanOps → «Уведомления» и включите «Допуск уведомлений».</li>
      <li>Если CleanOps нет в списке, откройте сайт в Safari, добавьте его на экран «Домой» и запустите с иконки.</li>
    </ol> : <ol>
      <li>Нажмите на значок настроек сайта слева от адреса в браузере.</li>
      <li>В разрешениях сайта включите уведомления. Если нужно, откройте «Настройки сайта».</li>
      <li>Проверьте, что уведомления браузера разрешены в настройках системы.</li>
    </ol>}
    <p className={styles.pushHelpReturn}>Вернитесь в CleanOps, обновите страницу и нажмите «Включить уведомления».</p>
  </div>;
}

function PushIcon({name}) {
  const paths = {
    bell: <><path d="M18 8a6 6 0 0 0-12 0c0 7-3 7-3 9h18c0-2-3-2-3-9Z"/><path d="M10 21h4"/></>,
    check: <path d="m5 12 4 4L19 6"/>,
    send: <><path d="m22 2-7 20-4-9-9-4Z"/><path d="m22 2-11 11"/></>,
    info: <><circle cx="12" cy="12" r="9"/><path d="M12 11v6m0-10v.01"/></>,
  };
  return <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">{paths[name]}</svg>;
}
