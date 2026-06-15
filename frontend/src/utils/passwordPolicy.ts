const minPasswordLength = 12

const weakPasswords = new Set([
  'admin',
  'admin123',
  'password',
  'password123',
  'ops123',
  'change-me',
  'change-me-in-local-dev',
  '123456',
  '12345678',
  'qwerty123',
])

export const passwordPolicyText = '至少 12 位，包含大写字母、小写字母、数字和符号'

export function validatePasswordPolicy(password: string): string | null {
  if (password.length < minPasswordLength) {
    return `密码至少 ${minPasswordLength} 位`
  }
  if (weakPasswords.has(password.trim().toLowerCase())) {
    return '密码过于简单'
  }
  if (!/[a-z]/.test(password) || !/[A-Z]/.test(password) || !/[0-9]/.test(password) || !/[^A-Za-z0-9]/.test(password)) {
    return passwordPolicyText
  }
  return null
}
