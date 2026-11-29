// Serve a signed, higher build to one disposable Grader Proof bundle.
const { execFileSync } = require("node:child_process");
const { generateKeyPairSync, sign } = require("node:crypto");
const { once } = require("node:events");
const fs = require("node:fs/promises");
const http = require("node:http");
const path = require("node:path");

exports.prepare = async function prepare(dir, binary) {
  const bundle = path.resolve(path.dirname(binary), "../..");
  const archive = path.join(dir, "update.zip");
  const plist = app => path.join(app, "Contents/Info.plist");
  const version = app => execFileSync("plutil", ["-extract", "CFBundleVersion", "raw", "-o", "-", plist(app)], { encoding: "utf8" }).trim();
  const original = version(bundle);
  const next = String(Number(original) + 1);
  const { privateKey, publicKey } = generateKeyPairSync("ed25519");
  const publicValue = Buffer.from(publicKey.export({ format: "jwk" }).x, "base64url").toString("base64");
  const signature = bytes => sign(null, bytes, privateKey).toString("base64");
  let feed, zip, downloaded = false;
  const host = http.createServer((req, res) => {
    if (req.url === "/update.zip") {
      downloaded = true;
      res.writeHead(200, { "Content-Type": "application/zip", "Content-Length": zip.length }).end(zip);
    } else if (req.url.split("?")[0] === "/appcast.xml")
      res.writeHead(200, { "Content-Type": "application/rss+xml" }).end(feed);
    else res.writeHead(404).end();
  });
  host.listen(0, "127.0.0.1");
  await once(host, "listening");
  host.unref();
  try {
    const origin = "http://localhost:" + host.address().port;
    execFileSync("python3", ["-c", [
      "import plistlib,sys,pathlib",
      "p=pathlib.Path(sys.argv[1]); d=plistlib.loads(p.read_bytes())",
      "d.update(SUFeedURL=sys.argv[2],SUPublicEDKey=sys.argv[3],NSAppTransportSecurity={'NSAllowsLocalNetworking':True})",
      "p.write_bytes(plistlib.dumps(d))",
    ].join("\n"), plist(bundle), origin + "/appcast.xml", publicValue]);
    execFileSync("codesign", ["--force", "-s", "-", bundle]);
    const update = path.join(dir, "Update", path.basename(bundle));
    await fs.mkdir(path.dirname(update));
    execFileSync("ditto", [bundle, update]);
    execFileSync("plutil", ["-replace", "CFBundleVersion", "-string", next, plist(update)]);
    execFileSync("plutil", ["-replace", "CFBundleShortVersionString", "-string", "2.0.0", plist(update)]);
    execFileSync("codesign", ["--force", "-s", "-", update]);
    execFileSync("ditto", ["-c", "-k", "--keepParent", update, archive]);
    zip = await fs.readFile(archive);
    const body = Buffer.from('<?xml version="1.0" encoding="utf-8"?>\n' +
      '<rss version="2.0" xmlns:sparkle="http://www.andymatuschak.org/xml-namespaces/sparkle"><channel><title>Grader QA</title><item>' +
      '<title>Grader QA 2.0.0</title><sparkle:version>' + next + '</sparkle:version><sparkle:shortVersionString>2.0.0</sparkle:shortVersionString>' +
      '<description>Disposable local verification build.</description><enclosure url="' + origin + '/update.zip" length="' + zip.length +
      '" type="application/octet-stream" sparkle:edSignature="' + signature(zip) + '"/></item></channel></rss>\n');
    feed = Buffer.concat([body, Buffer.from("<!-- sparkle-signatures:\nedSignature: " + signature(body) + "\nlength: " + body.length + "\n-->\n")]);
    await fs.writeFile(path.join(dir, "verification-run"), "");
    return { original, next, version: () => version(bundle), downloaded: () => downloaded, close: () => host.close() };
  } catch (error) {
    host.close();
    throw error;
  }
};
