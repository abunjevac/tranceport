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

export function formatTime(iso: string): string {
  return new Date(iso).toLocaleString();
}

export function baseName(path: string): string {
  return path.split(/[\\/]/).pop() ?? path;
}
