// 与 server/internal/api 的 JSON 视图一一对应；列表中的 password / value 永远是掩码。

export interface SessionInfo {
  login: string
  avatarUrl: string
  hasWebAuthn: boolean
}

export interface System {
  id: string
  name: string
  url: string
  env: string
  category: string
  remark: string
  accountCount: number
  createdAt: string
  updatedAt: string
}

export interface Account {
  id: string
  systemId: string
  username: string
  password: string
  hasValue: boolean
  remark: string
  favorite: boolean
  createdAt: string
  updatedAt: string
}

export interface Secret {
  id: string
  name: string
  type: string
  service: string
  systemId?: string
  value: string
  hasValue: boolean
  expiresAt?: string
  remark: string
  expired: boolean
  expiringSoon: boolean
  createdAt: string
  updatedAt: string
}

// 后端 DisallowUnknownFields，提交体只能包含允许字段，故单独定义输入类型。
export interface SystemInput {
  name: string
  url: string
  env: string
  category: string
  remark: string
}

export interface AccountInput {
  systemId: string
  username: string
  password: string
  remark: string
  favorite: boolean
}

export interface SecretInput {
  name: string
  type: string
  service: string
  systemId: string
  value: string
  expiresAt: string
  remark: string
}

export const SYSTEM_ENVS = ['生产', '测试', '开发', '其他'] as const
export const SECRET_TYPES = ['PAT', 'API Key', '其他'] as const
