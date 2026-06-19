const basePath = import.meta.env.BASE_URL || '/'

export function withBasePath(path: string) {
  const normalizedPath = path.startsWith('/') ? path.slice(1) : path
  if (basePath === '/') {
    return `/${normalizedPath}`
  }
  return `${basePath.replace(/\/+$/, '/')}${normalizedPath}`
}
