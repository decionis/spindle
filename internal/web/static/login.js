"use strict";
document.querySelector("#login-form").addEventListener("submit", async (event) => {
  event.preventDefault();
  const form = event.target, button = form.querySelector("button"), error = document.querySelector("#login-error");
  button.disabled = true;
  error.hidden = true;
  try {
    const response = await fetch("/api/login", {method: "POST", headers: {"Content-Type": "application/json", "X-Spindle-Client": "1"}, body: JSON.stringify({token: form.elements.token.value}), signal: AbortSignal.timeout(10000)});
    const value = await response.json();
    if (!response.ok) throw new Error(value.error || "Sign in failed.");
    form.reset();
    location.replace("/app");
  } catch (failure) {
    error.textContent = failure.message;
    error.hidden = false;
    button.disabled = false;
  }
});
