// WebAuthn 选项中的二进制字段由 go-webauthn 以 base64url 字符串传输，
// 调用 navigator.credentials 前需转成 ArrayBuffer，返回的凭据再转回 base64url 字符串。

// go-webauthn 的 BeginRegistration/BeginLogin 返回 { publicKey: ... } 包装结构，
// 其中 challenge / user.id / allowCredentials.id 仍为 base64url 字符串。
interface EncodedCreationPublicKey extends Omit<PublicKeyCredentialCreationOptions, 'challenge' | 'user' | 'excludeCredentials'> {
  challenge: string
  user: Omit<PublicKeyCredentialUserEntity, 'id'> & { id: string }
  excludeCredentials?: Array<Omit<PublicKeyCredentialDescriptor, 'id'> & { id: string }>
}

interface EncodedRequestPublicKey extends Omit<PublicKeyCredentialRequestOptions, 'challenge' | 'allowCredentials'> {
  challenge: string
  allowCredentials?: Array<Omit<PublicKeyCredentialDescriptor, 'id'> & { id: string }>
}

export interface EncodedCreationOptions {
  publicKey: EncodedCreationPublicKey
}

export interface EncodedRequestOptions {
  publicKey: EncodedRequestPublicKey
}

function b64urlToBuffer(s: string): ArrayBuffer {
  const bin = atob(s.replace(/-/g, '+').replace(/_/g, '/').padEnd(Math.ceil(s.length / 4) * 4, '='))
  const bytes = new Uint8Array(bin.length)
  for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i)
  return bytes.buffer
}

function bufferToB64url(buf: ArrayBuffer): string {
  let bin = ''
  for (const b of new Uint8Array(buf)) bin += String.fromCharCode(b)
  return btoa(bin).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '')
}

export function decodeCreationOptions(o: EncodedCreationOptions): PublicKeyCredentialCreationOptions {
  const pk = o.publicKey
  return {
    ...pk,
    challenge: b64urlToBuffer(pk.challenge),
    user: { ...pk.user, id: b64urlToBuffer(pk.user.id) },
    excludeCredentials: pk.excludeCredentials?.map((c) => ({ ...c, id: b64urlToBuffer(c.id) })),
  }
}

export function decodeRequestOptions(o: EncodedRequestOptions): PublicKeyCredentialRequestOptions {
  const pk = o.publicKey
  return {
    ...pk,
    challenge: b64urlToBuffer(pk.challenge),
    allowCredentials: pk.allowCredentials?.map((c) => ({ ...c, id: b64urlToBuffer(c.id) })),
  }
}

export async function createCredential(o: PublicKeyCredentialCreationOptions) {
  const cred = await navigator.credentials.create({ publicKey: o })
  if (!(cred instanceof PublicKeyCredential)) throw new Error('浏览器未返回公钥凭据')
  const resp = cred.response
  if (!(resp instanceof AuthenticatorAttestationResponse)) throw new Error('浏览器返回的注册响应类型不正确')
  return {
    id: cred.id,
    rawId: bufferToB64url(cred.rawId),
    type: cred.type,
    authenticatorAttachment: cred.authenticatorAttachment,
    clientExtensionResults: cred.getClientExtensionResults(),
    response: {
      attestationObject: bufferToB64url(resp.attestationObject),
      clientDataJSON: bufferToB64url(resp.clientDataJSON),
      transports: resp.getTransports().filter(Boolean),
    },
  }
}

export async function getCredential(o: PublicKeyCredentialRequestOptions) {
  const cred = await navigator.credentials.get({ publicKey: o })
  if (!(cred instanceof PublicKeyCredential)) throw new Error('浏览器未返回公钥凭据')
  const resp = cred.response
  if (!(resp instanceof AuthenticatorAssertionResponse)) throw new Error('浏览器返回的断言响应类型不正确')
  return {
    id: cred.id,
    rawId: bufferToB64url(cred.rawId),
    type: cred.type,
    authenticatorAttachment: cred.authenticatorAttachment,
    clientExtensionResults: cred.getClientExtensionResults(),
    response: {
      authenticatorData: bufferToB64url(resp.authenticatorData),
      clientDataJSON: bufferToB64url(resp.clientDataJSON),
      signature: bufferToB64url(resp.signature),
      userHandle: resp.userHandle ? bufferToB64url(resp.userHandle) : null,
    },
  }
}
