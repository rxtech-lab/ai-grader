/**
 * Standalone Solidity compiler worker.
 * Runs as a subprocess to isolate solc's Node.js-specific code from Bun's ESM runtime.
 *
 * Input: Solidity code via stdin
 * Output: JSON with { abi, bytecode, contractName } or { error }
 */
import solc from "solc";
import { join } from "path";
import { readFileSync } from "fs";

// OpenZeppelin contracts directory (relative to this worker file)
const ozContractsDir = join(
  import.meta.dir,
  "..",
  "contracts",
  "open-zeppelin",
  "contracts"
);

/**
 * Import callback for solc to resolve external imports.
 * Handles @openzeppelin/* imports and relative imports within OpenZeppelin.
 */
function findImports(
  importPath: string
): { contents: string } | { error: string } {
  try {
    let fullPath: string;

    // Handle @openzeppelin imports
    if (importPath.startsWith("@openzeppelin/contracts/")) {
      const relativePath = importPath.replace("@openzeppelin/contracts/", "");
      fullPath = join(ozContractsDir, relativePath);
    }
    // Handle relative imports within OpenZeppelin (e.g., "../utils/Context.sol")
    else if (importPath.startsWith("./") || importPath.startsWith("../")) {
      // For relative imports, resolve relative to ozContractsDir
      fullPath = join(ozContractsDir, importPath);
    } else {
      return { error: `Unknown import: ${importPath}` };
    }

    // Synchronous read required by solc callback
    const contents = readFileSync(fullPath, "utf8");
    return { contents };
  } catch (e) {
    return { error: `File not found: ${importPath}` };
  }
}

async function main() {
  try {
    // Read Solidity code from stdin
    const code = await Bun.stdin.text();

    if (!code.trim()) {
      console.log(JSON.stringify({ error: "No Solidity code provided" }));
      process.exit(1);
    }

    const input = {
      language: "Solidity",
      sources: {
        "Contract.sol": {
          content: code,
        },
      },
      settings: {
        outputSelection: {
          "*": {
            "*": ["abi", "evm.bytecode.object"],
          },
        },
      },
    };

    const output = JSON.parse(
      solc.compile(JSON.stringify(input), { import: findImports })
    );

    // Check for compilation errors
    if (output.errors) {
      const errors = output.errors.filter((e: any) => e.severity === "error");
      if (errors.length > 0) {
        console.log(
          JSON.stringify({
            error: `Solidity compilation failed:\n${errors
              .map((e: any) => e.formattedMessage)
              .join("\n")}`,
          })
        );
        process.exit(1);
      }
    }

    // Get the first contract from the output
    const contracts = output.contracts["Contract.sol"];
    if (!contracts) {
      console.log(
        JSON.stringify({ error: "No contracts found in compilation output" })
      );
      process.exit(1);
    }

    const contractName = Object.keys(contracts)[0];
    if (!contractName) {
      console.log(
        JSON.stringify({ error: "No contract found in Solidity code" })
      );
      process.exit(1);
    }

    const contract = contracts[contractName];
    const abi = contract.abi;
    const bytecode = contract.evm.bytecode.object;

    if (!bytecode) {
      console.log(
        JSON.stringify({
          error:
            "No bytecode generated - contract may be abstract or interface",
        })
      );
      process.exit(1);
    }

    // Output result as JSON
    console.log(JSON.stringify({ abi, bytecode, contractName }));
  } catch (err) {
    console.log(
      JSON.stringify({
        error: err instanceof Error ? err.message : String(err),
      })
    );
    process.exit(1);
  }
}

main();
