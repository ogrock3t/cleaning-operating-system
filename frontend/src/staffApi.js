export async function request(path, {method = "GET", data, csrf, signal} = {}) {
  const headers = {};
  if (data !== undefined) headers["Content-Type"] = "application/json";
  if (csrf) headers["X-CSRF-Token"] = csrf;

  const response = await fetch(`/api/v1${path}`, {
    method,
    headers,
    body: data === undefined ? undefined : JSON.stringify(data),
    cache: "no-store",
    signal,
  });
  const result = response.status === 204 ? null : await response.json().catch(() => null);
  if (!response.ok) {
    const error = new Error(result?.message || "Сервис недоступен. Попробуйте ещё раз.");
    error.status = response.status;
    throw error;
  }
  return result;
}
