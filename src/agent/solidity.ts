import {
  ethers,
  ContractFactory,
  Contract,
  JsonRpcProvider,
  Wallet,
} from "ethers";
import { join } from "path";

const pk1 =
  "0xac0974bec39a17e36ba4a6b4d238ff944bacb478cbed5efcae784d7bf4f2ff80";
const pk2 =
  "0x59c6995e998f97a5a0044966f0945389dc9e86dae88c7a8412f4603b6b78690d";
const pk3 =
  "0x5de4111afa1a4b94908f83103eb1f1706367c2e68ca870fc3fb9a804cdab365a";
const pk4 =
  "0x7c852118294e51e653712a81e05800f419141751be58f605c371e15141b007a6";
const pk5 =
  "0x47e179ec197488593b187f80a00eb0da91f1b9d0b13f8733639f19c30a34926a";
const pk6 =
  "0x8b3a350cf5c34c9194ca85829a2df0ec3153be0318b5e2d3348e872092edffba";

export type User = "user1" | "user2" | "user3" | "user4" | "user5" | "user6";

const userKeys: Record<User, string> = {
  user1: pk1,
  user2: pk2,
  user3: pk3,
  user4: pk4,
  user5: pk5,
  user6: pk6,
};

const network = "http://127.0.0.1:8545";

// Create a fresh provider (to avoid nonce caching issues)
function getProvider(): JsonRpcProvider {
  return new JsonRpcProvider(network);
}

// Get wallet for a user (creates fresh wallet each time to avoid nonce issues)
function getWallet(user: User): Wallet {
  const provider = getProvider();
  return new Wallet(userKeys[user], provider);
}

/**
 * Compile Solidity code using solc v0.8.23 via subprocess.
 * Uses a separate worker process to isolate solc's Node.js-specific code.
 */
async function compileSolidity(code: string): Promise<{
  abi: any[];
  bytecode: string;
  contractName: string;
}> {
  const workerPath = join(import.meta.dir, "compile-solidity-worker.ts");

  // Verify worker exists
  const workerFile = Bun.file(workerPath);
  if (!(await workerFile.exists())) {
    console.error(`Solidity worker not found at: ${workerPath}`);
    throw new Error(`Solidity worker not found at: ${workerPath}`);
  }

  const proc = Bun.spawn(["bun", workerPath], {
    stdin: new Blob([code]),
    stdout: "pipe",
    stderr: "pipe",
  });

  const [stdout, stderr] = await Promise.all([
    new Response(proc.stdout).text(),
    new Response(proc.stderr).text(),
  ]);

  await proc.exited;

  if (!stdout.trim()) {
    throw new Error(
      `Solidity compilation failed (worker: ${workerPath}): ${
        stderr || "No output"
      }`
    );
  }

  let result;
  try {
    result = JSON.parse(stdout);
  } catch {
    throw new Error(
      `Failed to parse compilation output: ${stdout.slice(
        0,
        500
      )}\nstderr: ${stderr}`
    );
  }

  if (result.error) {
    throw new Error(result.error);
  }

  return {
    abi: result.abi,
    bytecode: result.bytecode,
    contractName: result.contractName,
  };
}

/**
 * Check if Anvil is running
 */
export async function isAnvilRunning(): Promise<boolean> {
  try {
    const provider = getProvider();
    await provider.getNetwork();
    return true;
  } catch {
    return false;
  }
}

/**
 * Compile and deploy a Solidity contract to the local blockchain (Anvil).
 * @param code - The Solidity code to compile and deploy
 * @param user - The user account to deploy from
 * @param constructorArgs - Optional constructor arguments to pass to the contract
 * @returns The contract address and the ABI
 */
export async function compileAndDeploySolidity(
  code: string,
  user: User,
  constructorArgs: any[] = []
): Promise<{ contractAddress: string; abi: string }> {
  // Compile the contract
  const { abi, bytecode } = await compileSolidity(code);

  // Get wallet for the user
  const wallet = getWallet(user);

  // Create contract factory and deploy with constructor arguments
  const factory = new ContractFactory(abi, bytecode, wallet);
  const contract = await factory.deploy(...constructorArgs);

  // Wait for deployment to complete
  await contract.waitForDeployment();

  // Get the contract address
  const contractAddress = await contract.getAddress();

  return {
    contractAddress,
    abi: JSON.stringify(abi),
  };
}

/**
 * Call a function on a contract.
 * @param contractAddress - The address of the contract
 * @param functionName - The name of the function to call
 * @param abi - The ABI of the contract (JSON string)
 * @param user - The user account to call from
 * @param args - The arguments to pass to the function
 * @param value - Optional ETH value to send with the transaction (in ether, e.g., "1.5" for 1.5 ETH)
 * @returns The result of the function call
 */
export async function callSolidityFunction(
  contractAddress: string,
  functionName: string,
  abi: string,
  user: User,
  args: any[] = [],
  value?: string
): Promise<any> {
  // Parse the ABI
  const parsedAbi = JSON.parse(abi);

  // Get wallet for the user
  const wallet = getWallet(user);

  // Create contract instance
  const contract = new Contract(contractAddress, parsedAbi, wallet);

  // Find the function in the ABI
  const functionAbi = parsedAbi.find(
    (item: any) => item.type === "function" && item.name === functionName
  );

  if (!functionAbi) {
    throw new Error(`Function '${functionName}' not found in contract ABI`);
  }

  // Check if it's a read-only function
  const isReadOnly =
    functionAbi.stateMutability === "view" ||
    functionAbi.stateMutability === "pure";

  // Get the function from the contract
  const contractFunction = contract.getFunction(functionName);
  if (!contractFunction) {
    throw new Error(`Function '${functionName}' not found on contract`);
  }

  if (isReadOnly) {
    // Call the function (read-only)
    const result = await contractFunction(...args);
    return serializeResult(result);
  } else {
    // Send a transaction (state-changing)
    const txOptions = value ? { value: ethers.parseEther(value) } : {};
    const tx = await contractFunction(...args, txOptions);
    const receipt = await tx.wait();

    return {
      transactionHash: receipt.hash,
      status: receipt.status === 1 ? "success" : "failed",
      gasUsed: receipt.gasUsed.toString(),
      blockNumber: receipt.blockNumber,
    };
  }
}

/**
 * Get all events from a contract.
 * @param contractAddress - The address of the contract
 * @param abi - The ABI of the contract (JSON string)
 * @param eventName - Optional event name to filter by
 * @returns The events
 */
export async function getEventsFromContract(
  contractAddress: string,
  abi: string,
  eventName?: string
): Promise<any[]> {
  // Parse the ABI
  const parsedAbi = JSON.parse(abi);

  // Create contract instance with provider (read-only)
  const provider = getProvider();
  const contract = new Contract(contractAddress, parsedAbi, provider);

  // Get all events from block 0 to latest
  let logs;
  if (eventName) {
    const filterFn = contract.filters[eventName];
    if (!filterFn) {
      throw new Error(`Event '${eventName}' not found in contract ABI`);
    }
    const filter = filterFn();
    logs = await contract.queryFilter(filter, 0, "latest");
  } else {
    // Get all events - query each event type in the ABI
    const eventAbis = parsedAbi.filter((item: any) => item.type === "event");
    logs = [];
    for (const eventAbi of eventAbis) {
      const filterFn = contract.filters[eventAbi.name];
      if (filterFn) {
        const eventLogs = await contract.queryFilter(filterFn(), 0, "latest");
        logs.push(...eventLogs);
      }
    }
    // Sort by block number
    logs.sort((a, b) => (a.blockNumber || 0) - (b.blockNumber || 0));
  }

  // Format the events
  return logs.map((log) => {
    // Handle both EventLog and Log types
    if ("args" in log && log.args) {
      const eventLog = log as ethers.EventLog;
      return {
        eventName: eventLog.eventName || "Unknown",
        args: serializeEventArgs(eventLog.args),
        blockNumber: eventLog.blockNumber,
        transactionHash: eventLog.transactionHash,
      };
    } else {
      // For logs without parsed args, try to decode manually
      return {
        eventName: "Unknown",
        args: {},
        blockNumber: log.blockNumber,
        transactionHash: log.transactionHash,
      };
    }
  });
}

/**
 * Serialize a result, handling BigInt and other special types
 */
function serializeResult(result: any): any {
  if (typeof result === "bigint") {
    return result.toString();
  }
  if (Array.isArray(result)) {
    return result.map(serializeResult);
  }
  if (result && typeof result === "object") {
    const serialized: Record<string, any> = {};
    for (const key of Object.keys(result)) {
      serialized[key] = serializeResult(result[key]);
    }
    return serialized;
  }
  return result;
}

/**
 * Serialize event arguments
 */
function serializeEventArgs(args: any): Record<string, any> {
  if (!args) return {};

  const result: Record<string, any> = {};

  // ethers returns a Result object which has both numeric and named keys
  // We want the named keys, and we need to handle the Result object properly
  if (args.toObject && typeof args.toObject === "function") {
    // Use toObject() if available (ethers v6 Result)
    const obj = args.toObject();
    for (const key of Object.keys(obj)) {
      result[key] = serializeResult(obj[key]);
    }
  } else {
    // Fallback: iterate over keys
    for (const key of Object.keys(args)) {
      // Skip numeric keys (they're duplicates of named keys)
      if (!isNaN(Number(key))) continue;
      result[key] = serializeResult(args[key]);
    }
  }

  return result;
}
