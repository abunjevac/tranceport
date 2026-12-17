export function formatSize(n: number | undefined): string {
  if (!n) {
    return '0 B';
  }

  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  let v = n;
  let i = 0;

  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }

  return `${i === 0 ? v : v.toFixed(1)} ${units[i]}`;
}

const weekdays = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'];

const pad = (n: number) => String(n).padStart(2, '0');

// formatTime renders local time as mm-dd-yyyy hh:mm:ss (Dow)
export function formatTime(iso: string): string {
  const d = new Date(iso);
  const date = `${pad(d.getMonth() + 1)}-${pad(d.getDate())}-${d.getFullYear()}`;
  const time = `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;

  return `${date} ${time} (${weekdays[d.getDay()]})`;
}

export function baseName(path: string): string {
  return path.split(/[\\/]/).pop() ?? path;
}
