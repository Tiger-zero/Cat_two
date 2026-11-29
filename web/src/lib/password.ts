// bcrypt's limit is measured in UTF-8 bytes; the minimum counts Unicode code points.
export const isValidNewPassword = (password: string): boolean =>
  Array.from(password).length >= 12 && new TextEncoder().encode(password).byteLength <= 72;
