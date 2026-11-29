import { createPublicKey, verify } from "node:crypto";
import { readFileSync } from "node:fs";

const [base64Key, base64Signature, file] = process.argv.slice(2);
const raw = Buffer.from(base64Key, "base64");
if (raw.length !== 32) throw new Error("Invalid grader public key");
const key = createPublicKey({ key: { kty: "OKP", crv: "Ed25519", x: raw.toString("base64url") }, format: "jwk" });
if (!verify(null, readFileSync(file), key, Buffer.from(base64Signature, "base64"))) {
  throw new Error("Grader Ed25519 signature verification failed");
}
