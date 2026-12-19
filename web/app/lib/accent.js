// Keep the default in sync with topbar.css, which also styles the login page.
export const accents = [
  ["Cinnamon", "#f47b35"],
  ["Gold", "#f6bc48"],
  ["Mint", "#54d9a8"],
  ["Aqua", "#49d1de"],
  ["Sky", "#65afff"],
  ["Lilac", "#b698ff"],
  ["Rose", "#ff85b4"],
  ["Coral", "#ff8175"],
];

const key = (userId) => `cinnamon.accent.${userId}`;

export function savedAccent(userId) {
  try {
    const saved = localStorage.getItem(key(userId));
    return accents.find(([name]) => name === saved) || accents[0];
  } catch {
    return accents[0];
  }
}

export function applyAccent(accent) {
  const style = document.documentElement.style;
  if (!accent || accent === accents[0]) style.removeProperty("--accent");
  else style.setProperty("--accent", accent[1]);
}

export function saveAccent(userId, accent) {
  applyAccent(accent);
  localStorage.setItem(key(userId), accent[0]);
}
