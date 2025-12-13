const pk1 =
  "0xac0974bec39a17e36ba4a6b4d238ff944bacb478cbed5efcae784d7bf4f2ff80";
const pk2 =
  "0x59c6995e998f97a5a0044966f0945389dc9e86dae88c7a8412f4603b6b78690d";
const pk3 =
  "0x5de4111afa1a4b94908f83103eb1f1706367c2e68ca870fc3fb9a804cdab365a";
const pk4 =
  "0x7c852118294e51e653712a81e05800f419141751be58f605c371e15141b007a6";
const pk5 =
  "0x8b3a350cf5c34c9194ca85829a2df0ec3153be0318b5e2d3348e872092edffba";
const pk6 =
  "0x8b3a350cf5c34c9194ca85829a2df0ec3153be0318b5e2d3348e872092edffba";

export type User = "user1" | "user2" | "user3" | "user4" | "user5" | "user6";

const network = "http://127.0.0.1:8545";
/**
 * Compile and deploy a Solidity contract to the local blockchain (Anvil).
 * @param code - The Solidity code to compile and deploy
 * @returns The contract address and the ABI
 */
export async function compileAndDeploySolidity(
  code: string,
  user: User
): Promise<{ contractAddress: string; abi: string }> {}

/**
 * Call a function on a contract.
 * @param contractAddress - The address of the contract
 * @param functionName - The name of the function to call
 * @param args - The arguments to pass to the function
 * @returns The result of the function call
 */
export async function callSolidityFunction(
  contractAddress: string,
  functionName: string,
  abi: string,
  user: User,
  ...args: any[]
): Promise<any> {}

/**
 * Get all events from a contract.
 * @param contractAddress - The address of the contract
 * @returns The events
 */
export async function getEventsFromContract(
  contractAddress: string,
  abi: string,
  user?: User
): Promise<any[]> {}
