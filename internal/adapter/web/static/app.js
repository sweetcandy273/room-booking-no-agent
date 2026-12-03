// Room booking UI. Talks only to the same-origin REST API under /api/v1.
// All user-supplied text is rendered with textContent, never as HTML.
"use strict";

const API = "/api/v1";
const ROOM_PAGE = 100;
const TZ = (Intl.DateTimeFormat().resolvedOptions().timeZone) || "";

const state = {
  rooms: [],
  nextCursor: null,
  roomId: null,
  day: "", // YYYY-MM-DD in the browser's time zone
  listToken: 0,
};

// ---------- API ----------

class ApiError extends Error {
  constructor(status, message, fields) {
    super(message);
    this.status = status;
    this.fields = fields || [];
  }
}

const DETAIL_TH = {
  "room is already booked for an overlapping time range": "ช่วงเวลานี้มีคนจองแล้ว กรุณาเลือกเวลาอื่น",
  "room name already exists": "มีห้องชื่อนี้อยู่แล้ว",
  "booking is already cancelled": "การจองนี้ถูกยกเลิกไปแล้ว",
  "booking has already ended and cannot be cancelled": "การจองนี้จบไปแล้ว ยกเลิกไม่ได้",
  "room not found": "ไม่พบห้องนี้ อาจถูกลบไปแล้ว",
  "booking not found": "ไม่พบการจองนี้",
};

const FIELD_TH = {
  name: "ชื่อห้อง",
  capacity: "จำนวนที่นั่ง",
  booked_by: "ชื่อผู้จอง",
  title: "หัวข้อ",
  start_at: "เวลาเริ่ม",
  end_at: "เวลาสิ้นสุด",
  date: "วันที่",
  tz: "เขตเวลา",
  limit: "จำนวนต่อหน้า",
  after: "ตำแหน่งหน้า",
};

function fieldMessageTH(msg) {
  const fixed = {
    "is required": "ต้องกรอก",
    "must be at most 100 characters": "ยาวได้ไม่เกิน 100 ตัวอักษร",
    "must be at most 200 characters": "ยาวได้ไม่เกิน 200 ตัวอักษร",
    "must be between 1 and 10000": "ต้องอยู่ระหว่าง 1 ถึง 10,000",
    "must not be in the past": "เป็นเวลาที่ผ่านมาแล้ว (ห้ามจองย้อนหลัง)",
    "must be after start_at": "ต้องอยู่หลังเวลาเริ่ม",
    "booking must be at least 15 minutes": "ต้องจองอย่างน้อย 15 นาที",
    "booking must be at most 4 hours": "จองได้ไม่เกิน 4 ชั่วโมง",
  };
  if (fixed[msg]) return fixed[msg];
  const days = /^must be at most (\d+) days ahead$/.exec(msg);
  if (days) return "จองล่วงหน้าได้ไม่เกิน " + days[1] + " วัน";
  return msg;
}

function problemMessage(status, problem) {
  if (problem && problem.detail && DETAIL_TH[problem.detail]) return DETAIL_TH[problem.detail];
  if (status === 422) return "ข้อมูลไม่ถูกต้อง";
  if (status === 503) return "ระบบไม่ว่างชั่วคราว กรุณาลองใหม่อีกครั้ง";
  if (status === 404) return "ไม่พบข้อมูลที่ต้องการ";
  if (status === 409) return "ทำรายการนี้ไม่ได้ เพราะข้อมูลขัดกัน";
  if (status >= 500) return "ระบบขัดข้อง กรุณาลองใหม่ภายหลัง";
  return (problem && problem.detail) || "ทำรายการไม่สำเร็จ (" + status + ")";
}

async function api(method, path, body) {
  const opts = { method, headers: { Accept: "application/json" } };
  if (body !== undefined) {
    opts.headers["Content-Type"] = "application/json";
    opts.body = JSON.stringify(body);
  }
  let res;
  try {
    res = await fetch(API + path, opts);
  } catch (_) {
    throw new ApiError(0, "เชื่อมต่อเซิร์ฟเวอร์ไม่ได้ กรุณาลองใหม่อีกครั้ง");
  }
  if (res.status === 204) return null;
  let data = null;
  try {
    data = await res.json();
  } catch (_) {
    data = null;
  }
  if (!res.ok) {
    throw new ApiError(res.status, problemMessage(res.status, data), data && data.errors);
  }
  return data;
}

// ---------- DOM helpers ----------

const $ = (id) => document.getElementById(id);

function el(tag, opts, children) {
  const node = document.createElement(tag);
  const o = opts || {};
  if (o.className) node.className = o.className;
  if (o.text !== undefined) node.textContent = o.text;
  if (o.attrs) for (const [k, v] of Object.entries(o.attrs)) node.setAttribute(k, v);
  for (const child of children || []) node.append(child);
  return node;
}

let toastTimer = null;
function toast(message, isError) {
  const t = $("toast");
  t.textContent = message;
  t.classList.toggle("error", Boolean(isError));
  t.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { t.hidden = true; }, isError ? 6000 : 3000);
}

function showFormError(form, err) {
  const box = form.querySelector("[data-error]");
  if (!err) {
    box.hidden = true;
    box.textContent = "";
    return;
  }
  const lines = [err.message];
  for (const f of err.fields || []) {
    lines.push("• " + (FIELD_TH[f.field] || f.field) + ": " + fieldMessageTH(f.message));
  }
  box.textContent = lines.join("\n");
  box.hidden = false;
}

async function withBusy(button, fn) {
  button.disabled = true;
  try {
    return await fn();
  } finally {
    button.disabled = false;
  }
}

// ---------- time helpers (browser time zone) ----------

const pad = (n) => String(n).padStart(2, "0");
const dateKey = (d) => d.getFullYear() + "-" + pad(d.getMonth() + 1) + "-" + pad(d.getDate());

function parseDay(key) {
  const [y, m, d] = key.split("-").map(Number);
  return new Date(y, m - 1, d);
}

function shiftDay(key, delta) {
  const d = parseDay(key);
  d.setDate(d.getDate() + delta);
  return dateKey(d);
}

function atTime(dayKey, hhmm) {
  const d = parseDay(dayKey);
  const [h, m] = hhmm.split(":").map(Number);
  d.setHours(h, m, 0, 0);
  return d;
}

const timeFmt = new Intl.DateTimeFormat("th-TH", { hour: "2-digit", minute: "2-digit", hour12: false });
const dayFmt = new Intl.DateTimeFormat("th-TH", { day: "numeric", month: "short" });
const longDayFmt = new Intl.DateTimeFormat("th-TH", { weekday: "long", day: "numeric", month: "long", year: "numeric" });

function fmtTime(date, dayKey) {
  const t = timeFmt.format(date);
  return dateKey(date) === dayKey ? t : t + " (" + dayFmt.format(date) + ")";
}

// Next quarter hour from now when the chosen day is today, otherwise 09:00.
function suggestedSlot(dayKey) {
  let start = atTime(dayKey, "09:00");
  const now = new Date();
  if (dayKey === dateKey(now)) {
    start = new Date(now);
    start.setSeconds(0, 0);
    start.setMinutes(Math.ceil((start.getMinutes() + 1) / 15) * 15);
  }
  const end = new Date(start.getTime() + 60 * 60 * 1000);
  return { start: pad(start.getHours()) + ":" + pad(start.getMinutes()), end: pad(end.getHours()) + ":" + pad(end.getMinutes()) };
}

// ---------- rooms ----------

async function loadRooms(append) {
  const params = new URLSearchParams({ limit: String(ROOM_PAGE) });
  if (append && state.nextCursor) params.set("after", state.nextCursor);
  try {
    const page = await api("GET", "/rooms?" + params);
    state.rooms = append ? state.rooms.concat(page.data) : page.data;
    state.nextCursor = page.next_cursor;
    renderRooms();
  } catch (err) {
    toast(err.message, true);
  }
}

function renderRooms() {
  const list = $("room-list");
  list.replaceChildren();
  for (const room of state.rooms) {
    const btn = el("button", { className: "room-item", attrs: { type: "button" } }, [
      el("span", { className: "room-name", text: room.name }),
      el("span", { className: "badge", text: room.capacity + " ที่นั่ง" }),
    ]);
    if (room.id === state.roomId) btn.setAttribute("aria-current", "true");
    btn.addEventListener("click", () => selectRoom(room.id));
    list.append(el("li", {}, [btn]));
  }
  $("rooms-empty").hidden = state.rooms.length > 0;
  $("more-rooms").hidden = !state.nextCursor;
}

function selectRoom(id) {
  state.roomId = id;
  const room = state.rooms.find((r) => r.id === id);
  renderRooms();
  $("no-room").hidden = true;
  $("room-view").hidden = false;
  $("schedule-title").textContent = room ? room.name : "ห้อง #" + id;
  $("room-meta").textContent = room ? "รองรับ " + room.capacity + " ที่นั่ง" : "";
  showFormError($("booking-form"), null);
  setDay(state.day || dateKey(new Date()));
}

// ---------- bookings ----------

function setDay(key) {
  state.day = key;
  $("day").value = key;
  const slot = suggestedSlot(key);
  const form = $("booking-form");
  form.elements.start.value = slot.start;
  form.elements.end.value = slot.end;
  loadBookings();
}

async function loadBookings() {
  if (!state.roomId || !state.day) return;
  const token = ++state.listToken;
  const params = new URLSearchParams({ date: state.day });
  if (TZ) params.set("tz", TZ);
  $("tz-note").textContent = longDayFmt.format(parseDay(state.day)) + (TZ ? " · เวลาตามเขต " + TZ : "");
  try {
    const res = await api("GET", "/rooms/" + state.roomId + "/bookings?" + params);
    if (token !== state.listToken) return; // a newer request replaced this one
    renderBookings(res.data);
  } catch (err) {
    if (token !== state.listToken) return;
    renderBookings([]);
    toast(err.message, true);
  }
}

function renderBookings(bookings) {
  const list = $("booking-list");
  list.replaceChildren();
  const now = Date.now();
  for (const b of bookings) {
    const start = new Date(b.start_at);
    const end = new Date(b.end_at);
    const ended = end.getTime() <= now;
    const info = el("div", {}, [
      el("div", { className: "booking-title", text: b.title || "(ไม่มีหัวข้อ)" }),
      el("div", { className: "booking-who", text: "จองโดย " + b.booked_by }),
    ]);
    const item = el("li", { className: "booking" + (ended ? " past" : "") }, [
      el("span", { className: "booking-time", text: fmtTime(start, state.day) + " – " + fmtTime(end, state.day) }),
      info,
    ]);
    if (!ended) {
      const cancel = el("button", { className: "danger", text: "ยกเลิก", attrs: { type: "button" } });
      cancel.addEventListener("click", () => cancelBooking(b, cancel));
      item.append(cancel);
    } else {
      item.append(el("span", { className: "badge", text: "จบแล้ว" }));
    }
    list.append(item);
  }
  $("bookings-empty").hidden = bookings.length > 0;
}

async function cancelBooking(b, button) {
  const label = (b.title || "การจอง") + " " + timeFmt.format(new Date(b.start_at)) + "–" + timeFmt.format(new Date(b.end_at));
  if (!window.confirm("ยกเลิก \"" + label + "\" ของ " + b.booked_by + " ใช่ไหม?")) return;
  await withBusy(button, async () => {
    try {
      await api("DELETE", "/bookings/" + b.id);
      toast("ยกเลิกการจองแล้ว");
    } catch (err) {
      toast(err.message, true);
    }
    await loadBookings();
  });
}

// ---------- forms ----------

function onRoomSubmit(event) {
  event.preventDefault();
  const form = event.currentTarget;
  const button = form.querySelector("button[type=submit]");
  const capacity = Number(form.elements.capacity.value);
  withBusy(button, async () => {
    try {
      const room = await api("POST", "/rooms", {
        name: form.elements.name.value,
        capacity: Number.isInteger(capacity) ? capacity : 0,
      });
      showFormError(form, null);
      form.reset();
      toast("สร้างห้อง \"" + room.name + "\" แล้ว");
      await loadRooms(false);
      if (!state.rooms.some((r) => r.id === room.id)) state.rooms.push(room);
      selectRoom(room.id);
    } catch (err) {
      showFormError(form, err);
    }
  });
}

function onBookingSubmit(event) {
  event.preventDefault();
  const form = event.currentTarget;
  const button = form.querySelector("button[type=submit]");
  const startVal = form.elements.start.value;
  const endVal = form.elements.end.value;
  if (!startVal || !endVal) {
    showFormError(form, new ApiError(422, "กรุณาเลือกเวลาเริ่มและเวลาสิ้นสุด"));
    return;
  }
  const start = atTime(state.day, startVal);
  let end = atTime(state.day, endVal);
  if (end <= start) end = new Date(end.getTime() + 24 * 60 * 60 * 1000); // ends after midnight
  const bookedBy = form.elements.booked_by.value;
  withBusy(button, async () => {
    try {
      await api("POST", "/rooms/" + state.roomId + "/bookings", {
        booked_by: bookedBy,
        title: form.elements.title.value,
        start_at: start.toISOString(),
        end_at: end.toISOString(),
      });
      showFormError(form, null);
      form.elements.title.value = "";
      try { localStorage.setItem("booked_by", bookedBy); } catch (_) { /* storage disabled */ }
      toast("จองสำเร็จ " + timeFmt.format(start) + "–" + timeFmt.format(end));
      await loadBookings();
    } catch (err) {
      showFormError(form, err);
      if (err.status === 404) await loadRooms(false);
    }
  });
}

// ---------- start ----------

function init() {
  state.day = dateKey(new Date());
  $("day").value = state.day;
  try {
    const saved = localStorage.getItem("booked_by");
    if (saved) $("booking-form").elements.booked_by.value = saved;
  } catch (_) { /* storage disabled */ }

  $("room-form").addEventListener("submit", onRoomSubmit);
  $("booking-form").addEventListener("submit", onBookingSubmit);
  $("refresh-rooms").addEventListener("click", () => loadRooms(false));
  $("more-rooms").addEventListener("click", () => loadRooms(true));
  $("day").addEventListener("change", (e) => { if (e.target.value) setDay(e.target.value); });
  $("prev-day").addEventListener("click", () => setDay(shiftDay(state.day, -1)));
  $("next-day").addEventListener("click", () => setDay(shiftDay(state.day, 1)));
  $("today").addEventListener("click", () => setDay(dateKey(new Date())));

  loadRooms(false);
}

document.addEventListener("DOMContentLoaded", init);
