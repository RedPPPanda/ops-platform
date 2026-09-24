export interface NodeDisplayFields {
  description?: string | null
  hostname?: string | null
  management_ip?: string | null
}

export function nodeDisplayName(node?: NodeDisplayFields | null) {
  const description = String(node?.description || '').trim()
  const hostname = String(node?.hostname || '').trim()
  return description || hostname || '-'
}

export function nodeDisplayAddress(node?: NodeDisplayFields | null) {
  const managementIP = String(node?.management_ip || '').trim()
  const hostname = String(node?.hostname || '').trim()
  return managementIP || hostname || '-'
}
