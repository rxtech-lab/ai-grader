package runner

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"
)

func TestOutputLimit(t *testing.T) {
	var b outputBuffer
	source := strings.Repeat("a", 65536)
	n, err := io.Copy(&b, strings.NewReader(source))
	if err != nil || n != int64(len(source)) || !b.truncated || b.buf.Len() != 16<<10 {
		t.Fatal("output limit failed")
	}
}

func TestRejectUnsupportedRuntime(t *testing.T) {
	if _, err := Call(context.Background(), []byte(`{"language":"shell","code":"echo hello"}`)); err == nil {
		t.Fatal("unexpected runtime accepted")
	}
}

// Exercise the actual images, including TypeScript stdin handling and the
// compatibility of solc's bytecode target with the local chain.
func TestDockerRuntimes(t *testing.T) {
	if os.Getenv("GRADER_TEST_DOCKER") != "1" {
		t.Skip("set GRADER_TEST_DOCKER=1 after preparing the runner images")
	}
	const solidityCheck = `
const solc = require('solc');
const {BrowserProvider, ContractFactory} = require('ethers');
const ganache = require('ganache');
async function check() {
  const source = 'pragma solidity ^0.8.0; contract Demo { function nine() public pure returns (uint) { return 9; } }';
  const input = {language: 'Solidity', sources: {'Demo.sol': {content: source}}, settings: {
    evmVersion: 'shanghai', outputSelection: {'*': {'*': ['abi', 'evm.bytecode.object']}}
  }};
  const artifact = JSON.parse(solc.compile(JSON.stringify(input))).contracts['Demo.sol'].Demo;
  const rpc = ganache.provider({logging: {quiet: true}, chain: {hardfork: 'shanghai'}});
  try {
    const signer = await new BrowserProvider(rpc).getSigner();
    const contract = await new ContractFactory(artifact.abi, artifact.evm.bytecode.object, signer).deploy();
    await contract.waitForDeployment();
    console.log('result=' + await contract.nine());
  } finally {
    await rpc.disconnect();
  }
}
check().catch(err => { console.error(err); process.exitCode = 1; });`
	for _, tc := range []struct{ language, code string }{
		{"python", "print('result=' + str(3 * 3))"},
		{"javascript", "console.log('result=' + (3 * 3))"},
		{"typescript", "const n: number = 3 * 3; console.log('result=' + n)"},
		{"solidity", solidityCheck},
	} {
		t.Run(tc.language, func(t *testing.T) {
			args, err := json.Marshal(map[string]string{"language": tc.language, "code": tc.code})
			if err != nil {
				t.Fatal(err)
			}
			output, err := Call(t.Context(), args)
			if err != nil || !strings.Contains(output, "result=9") {
				t.Fatalf("runner output %q, error %v", output, err)
			}
		})
	}
}
