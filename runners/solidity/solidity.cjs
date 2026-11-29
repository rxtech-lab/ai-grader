const assert = require("node:assert/strict");
const solc = require("solc");
const { BrowserProvider, ContractFactory } = require("ethers");
const ganache = require("ganache");

async function smoke() {
  const input = {
    language: "Solidity",
    sources: { "Demo.sol": { content: "pragma solidity ^0.8.0; contract Demo { function nine() external pure returns (uint) { return 9; } }" } },
    settings: { evmVersion: "shanghai", outputSelection: { "*": { "*": ["abi", "evm.bytecode.object"] } } },
  };
  const output = JSON.parse(solc.compile(JSON.stringify(input)));
  const errors = (output.errors || []).filter((e) => e.severity === "error");
  assert.deepEqual(errors, []);
  const artifact = output.contracts["Demo.sol"].Demo;
  const chain = ganache.provider({ logging: { quiet: true }, chain: { hardfork: "shanghai" } });
  try {
    const signer = await new BrowserProvider(chain).getSigner();
    const contract = await new ContractFactory(artifact.abi, artifact.evm.bytecode.object, signer).deploy();
    await contract.waitForDeployment();
    assert.equal(await contract.nine(), 9n);
    console.log("Solidity compile, deploy and call passed");
  } finally {
    await chain.disconnect();
  }
}

smoke().catch((err) => { console.error(err); process.exitCode = 1; });
