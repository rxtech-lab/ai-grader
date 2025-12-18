import { $ } from "bun";

const OZ_VERSION = "v5.5.0";
const TARGET_DIR = "src/contracts/open-zeppelin";
const CONTRACTS_DIR = `${TARGET_DIR}/contracts`;

async function main() {
  // Skip if already exists
  if (await Bun.file(`${CONTRACTS_DIR}/token/ERC20/ERC20.sol`).exists()) {
    console.log("OpenZeppelin contracts already exist, skipping download.");
    return;
  }

  console.log(`Downloading OpenZeppelin contracts ${OZ_VERSION}...`);

  const tarballUrl = `https://github.com/OpenZeppelin/openzeppelin-contracts/archive/refs/tags/${OZ_VERSION}.tar.gz`;

  // Create target directory
  await $`mkdir -p ${TARGET_DIR}`;

  // Download and extract only contracts/ folder
  // Strip the version prefix from folder name (v5.5.0 -> 5.5.0)
  const versionWithoutV = OZ_VERSION.slice(1);
  await $`curl -sL ${tarballUrl} | tar -xz --strip-components=1 -C ${TARGET_DIR} openzeppelin-contracts-${versionWithoutV}/contracts`;

  console.log("OpenZeppelin contracts downloaded successfully!");
}

main().catch(console.error);
