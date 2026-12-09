/* No page cache: account and task data always come from the server. */
self.addEventListener("install", event => event.waitUntil(self.skipWaiting()));
self.addEventListener("activate", event => event.waitUntil(self.clients.claim()));

// Persist handled delivery IDs so a retried delivery does not alert the phone twice.
function firstDelivery(id) {
  return new Promise(resolve => {
    const request = indexedDB.open("cleanops-push", 1);
    request.onupgradeneeded = () => request.result.createObjectStore("deliveries").createIndex("expires", "expires");
    request.onerror = () => resolve(true);
    request.onsuccess = () => {
      const db = request.result;
      const transaction = db.transaction("deliveries", "readwrite");
      const store = transaction.objectStore("deliveries");
      let first = false;
      const found = store.get(id);
      found.onsuccess = () => {
        if (!found.result) {first = true; store.put({expires: Date.now() + 86400000}, id);}
        const expired = store.index("expires").openCursor(IDBKeyRange.upperBound(Date.now()));
        expired.onsuccess = () => {const cursor = expired.result; if (cursor) {cursor.delete(); cursor.continue();}};
      };
      transaction.oncomplete = () => {db.close(); resolve(first);};
      transaction.onerror = transaction.onabort = () => {db.close(); resolve(true);};
    };
  });
}
function taskURL(value) {
  try {const url = new URL(value || "/worker", self.location.origin); if (url.origin === self.location.origin && url.pathname === "/worker") return url.href;} catch {}
  return new URL("/worker", self.location.origin).href;
}
self.addEventListener("push", event => {
  event.waitUntil((async () => {
    let payload;
    try {payload = event.data?.json();} catch {return;}
    if (!payload?.id || !await firstDelivery(payload.id)) return;
    await self.registration.showNotification(payload.title || "CleanOps", {
      body: payload.body || "Появилась новая задача. Откройте кабинет сотрудника.",
      tag: `cleanops-${payload.id}`, renotify: false,
      icon: "/assets/push-icon-192.png", badge: "/assets/push-icon-192.png",
      data: {url: taskURL(payload.url)},
    });
  })());
});
self.addEventListener("notificationclick", event => {
  event.notification.close();
  event.waitUntil(openCabinet(taskURL(event.notification.data?.url)));
});

async function openCabinet(url) {
  try {
    const windows = await self.clients.matchAll({type: "window", includeUncontrolled: true});
    const cabinet = windows.find(client => client.url === url)
      || windows.find(client => new URL(client.url).origin === self.location.origin && new URL(client.url).pathname === "/worker");
    if (cabinet) {
      // Bring the app forward while the notification tap is still active.
      // Waiting for navigation first can lose that activation on mobile.
      const focused = await cabinet.focus();
      if (focused) {
        if (focused.url === url || await focused.navigate(url)) return;
      }
    }
  } catch {
    // Android may return a stale or discarded window. Open the app instead.
  }
  const opened = await self.clients.openWindow(url);
  // Some Android browsers open a window without bringing it to the front.
  if (opened) {
    try {await opened.focus();} catch { /* The destination has already opened. */ }
  }
}
