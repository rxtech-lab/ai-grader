import {
  describe,
  test,
  expect,
  beforeAll,
  afterAll,
  beforeEach,
} from "bun:test";
import {
  compileAndDeploySolidity,
  callSolidityFunction,
  getEventsFromContract,
  isAnvilRunning,
} from "./solidity";
import type { Subprocess } from "bun";

describe("solidity", () => {
  let anvilProcess: Subprocess | null = null;

  // Start Anvil before all tests
  beforeAll(async () => {
    // Check if Anvil is already running
    if (await isAnvilRunning()) {
      console.log("Anvil is already running, using existing instance");
      return;
    }

    // Start Anvil subprocess
    anvilProcess = Bun.spawn(
      ["anvil", "--host", "127.0.0.1", "--port", "8545"],
      {
        stdout: "pipe",
        stderr: "pipe",
      }
    );

    // Wait for Anvil to be ready
    const maxAttempts = 30;
    for (let i = 0; i < maxAttempts; i++) {
      if (await isAnvilRunning()) {
        console.log("Anvil started successfully");
        return;
      }
      await Bun.sleep(100);
    }

    throw new Error("Failed to start Anvil");
  });

  // Stop Anvil after all tests
  afterAll(async () => {
    if (anvilProcess) {
      anvilProcess.kill();
      anvilProcess = null;
    }
  });

  describe("compileAndDeploySolidity", () => {
    test("should compile and deploy a simple contract", async () => {
      const code = `
        // SPDX-License-Identifier: MIT
        pragma solidity ^0.8.0;

        contract SimpleStorage {
          uint256 public value;

          function setValue(uint256 _value) public {
            value = _value;
          }

          function getValue() public view returns (uint256) {
            return value;
          }
        }
      `;

      const { contractAddress, abi } = await compileAndDeploySolidity(
        null,
        code,
        "user1"
      );

      expect(contractAddress).toBeDefined();
      expect(contractAddress).toMatch(/^0x[a-fA-F0-9]{40}$/);
      expect(abi).toBeDefined();
      expect(JSON.parse(abi)).toBeArray();
    });

    test("should throw error for invalid Solidity code", async () => {
      const invalidCode = `
        pragma solidity ^0.8.0;

        contract Invalid {
          function broken() {
            // Missing return type causes error
            return 42;
          }
      `;

      expect(
        compileAndDeploySolidity(null, invalidCode, "user1")
      ).rejects.toThrow(/Solidity compilation failed/);
    });

    test("should be able to deploy a contract with a specific name", async () => {
      const code = `
        // SPDX-License-Identifier: MIT
        pragma solidity ^0.8.0;

        interface ISimpleStorage {
          function setValue(uint256 _value) external;
          function getValue() external view returns (uint256);
        }

        contract SimpleStorage is ISimpleStorage {
          uint256 public value;

          function setValue(uint256 _value) public override {
            value = _value;
          }

          function getValue() public view override returns (uint256) {
            return value;
          }
        }
      `;

      const { contractAddress, abi } = await compileAndDeploySolidity(
        "SimpleStorage",
        code,
        "user1"
      );

      expect(contractAddress).toBeDefined();
      expect(contractAddress).toMatch(/^0x[a-fA-F0-9]{40}$/);
      expect(abi).toBeDefined();
      expect(JSON.parse(abi)).toBeArray();
    });

    test("should throw error if contract name is not found", async () => {
      const code = `
        // SPDX-License-Identifier: MIT
        pragma solidity ^0.8.0;

        contract SimpleStorage {
          uint256 public value;
        }
      `;

      expect(
        compileAndDeploySolidity("InvalidContract", code, "user1")
      ).rejects.toThrow(/Contract 'InvalidContract' not found/);
    });

    test("should deploy with different users", async () => {
      const code = `
        // SPDX-License-Identifier: MIT
        pragma solidity ^0.8.0;

        contract Simple {
          uint256 public value = 100;
        }
      `;

      const result1 = await compileAndDeploySolidity(null, code, "user1");
      const result2 = await compileAndDeploySolidity(null, code, "user2");

      // Different deployments should have different addresses
      expect(result1.contractAddress).not.toBe(result2.contractAddress);
    });

    test("should deploy with constructor arguments", async () => {
      const code = `
        // SPDX-License-Identifier: MIT
        pragma solidity ^0.8.0;

        contract WithConstructor {
          uint256 public initialValue;
          string public name;
          address public owner;

          constructor(uint256 _value, string memory _name, address _owner) {
            initialValue = _value;
            name = _name;
            owner = _owner;
          }
        }
      `;

      const testAddress = "0x70997970C51812dc3A010C7d01b50e0d17dc79C8";
      const { contractAddress, abi } = await compileAndDeploySolidity(
        null,
        code,
        "user1",
        [42, "TestContract", testAddress]
      );

      expect(contractAddress).toBeDefined();
      expect(contractAddress).toMatch(/^0x[a-fA-F0-9]{40}$/);

      // Verify constructor arguments were set correctly
      const value = await callSolidityFunction(
        contractAddress,
        "initialValue",
        abi,
        "user1"
      );
      expect(value).toBe("42");

      const name = await callSolidityFunction(
        contractAddress,
        "name",
        abi,
        "user1"
      );
      expect(name).toBe("TestContract");

      const owner = await callSolidityFunction(
        contractAddress,
        "owner",
        abi,
        "user1"
      );
      expect(owner.toLowerCase()).toBe(testAddress.toLowerCase());
    });

    test("should deploy with constructor arguments including arrays", async () => {
      const code = `
        // SPDX-License-Identifier: MIT
        pragma solidity ^0.8.0;

        contract WithArrayConstructor {
          uint256[] public values;
          uint256 public length;

          constructor(uint256[] memory _values) {
            values = _values;
            length = _values.length;
          }

          function getValues() public view returns (uint256[] memory) {
            return values;
          }
        }
      `;

      const { contractAddress, abi } = await compileAndDeploySolidity(
        null,
        code,
        "user1",
        [[10, 20, 30, 40]]
      );

      expect(contractAddress).toBeDefined();

      // Verify array length
      const length = await callSolidityFunction(
        contractAddress,
        "length",
        abi,
        "user1"
      );
      expect(length).toBe("4");

      // Verify array values
      const values = await callSolidityFunction(
        contractAddress,
        "getValues",
        abi,
        "user1"
      );
      expect(values).toEqual(["10", "20", "30", "40"]);
    });
  });

  describe("callSolidityFunction", () => {
    test("should call view function", async () => {
      const code = `
        // SPDX-License-Identifier: MIT
        pragma solidity ^0.8.0;

        contract Counter {
          uint256 private count = 42;

          function getCount() public view returns (uint256) {
            return count;
          }
        }
      `;

      const { contractAddress, abi } = await compileAndDeploySolidity(
        null,
        code,
        "user1"
      );
      const result = await callSolidityFunction(
        contractAddress,
        "getCount",
        abi,
        "user1"
      );

      expect(result).toBe("42");
    });

    test("should call state-changing function", async () => {
      const code = `
        // SPDX-License-Identifier: MIT
        pragma solidity ^0.8.0;

        contract Counter {
          uint256 public count;

          function increment() public {
            count += 1;
          }
        }
      `;

      const { contractAddress, abi } = await compileAndDeploySolidity(
        null,
        code,
        "user1"
      );

      // Call increment
      const txResult = await callSolidityFunction(
        contractAddress,
        "increment",
        abi,
        "user1"
      );
      expect(txResult.status).toBe("success");

      // Verify the count increased
      const count = await callSolidityFunction(
        contractAddress,
        "count",
        abi,
        "user1"
      );
      expect(count).toBe("1");
    });

    test("should call function with arguments", async () => {
      const code = `
        // SPDX-License-Identifier: MIT
        pragma solidity ^0.8.0;

        contract Calculator {
          function add(uint256 a, uint256 b) public pure returns (uint256) {
            return a + b;
          }
        }
      `;

      const { contractAddress, abi } = await compileAndDeploySolidity(
        null,
        code,
        "user1"
      );
      const result = await callSolidityFunction(
        contractAddress,
        "add",
        abi,
        "user1",
        [10, 20]
      );

      expect(result).toBe("30");
    });

    test("should throw error for unknown function name", async () => {
      const code = `
        // SPDX-License-Identifier: MIT
        pragma solidity ^0.8.0;

        contract Empty {
          uint256 public value;
        }
      `;

      const { contractAddress, abi } = await compileAndDeploySolidity(
        null,
        code,
        "user1"
      );

      await expect(
        callSolidityFunction(contractAddress, "nonexistent", abi, "user1")
      ).rejects.toThrow(/Function 'nonexistent' not found/);
    });

    test("should call function as different users", async () => {
      const code = `
        // SPDX-License-Identifier: MIT
        pragma solidity ^0.8.0;

        contract WhoAmI {
          function getSender() public view returns (address) {
            return msg.sender;
          }
        }
      `;

      const { contractAddress, abi } = await compileAndDeploySolidity(
        null,
        code,
        "user1"
      );

      const sender1 = await callSolidityFunction(
        contractAddress,
        "getSender",
        abi,
        "user1"
      );
      const sender2 = await callSolidityFunction(
        contractAddress,
        "getSender",
        abi,
        "user2"
      );

      // Different users should have different addresses
      expect(sender1).not.toBe(sender2);
    });
  });

  describe("getEventsFromContract", () => {
    test("should retrieve emitted events", async () => {
      const code = `
        // SPDX-License-Identifier: MIT
        pragma solidity ^0.8.0;

        contract EventEmitter {
          event ValueChanged(uint256 indexed oldValue, uint256 indexed newValue);

          uint256 public value;

          function setValue(uint256 _value) public {
            uint256 oldValue = value;
            value = _value;
            emit ValueChanged(oldValue, _value);
          }
        }
      `;

      const { contractAddress, abi } = await compileAndDeploySolidity(
        null,
        code,
        "user1"
      );

      // Call setValue to emit an event
      await callSolidityFunction(contractAddress, "setValue", abi, "user1", [
        100,
      ]);

      // Get events
      const events = await getEventsFromContract(contractAddress, abi);

      expect(events.length).toBeGreaterThan(0);
      expect(events[0].eventName).toBe("ValueChanged");
      expect(events[0].args.oldValue).toBe("0");
      expect(events[0].args.newValue).toBe("100");
    });

    test("should filter events by name", async () => {
      const code = `
        // SPDX-License-Identifier: MIT
        pragma solidity ^0.8.0;

        contract MultiEvent {
          event EventA(uint256 value);
          event EventB(string message);

          function emitA(uint256 _value) public {
            emit EventA(_value);
          }

          function emitB(string memory _message) public {
            emit EventB(_message);
          }
        }
      `;

      const { contractAddress, abi } = await compileAndDeploySolidity(
        null,
        code,
        "user1"
      );

      await callSolidityFunction(contractAddress, "emitA", abi, "user1", [42]);
      await callSolidityFunction(contractAddress, "emitB", abi, "user1", [
        "hello",
      ]);

      // Filter for only EventA
      const eventsA = await getEventsFromContract(
        contractAddress,
        abi,
        "EventA"
      );

      expect(eventsA.length).toBe(1);
      expect(eventsA[0].eventName).toBe("EventA");
    });

    test("should return empty array for contract with no emitted events", async () => {
      const code = `
        // SPDX-License-Identifier: MIT
        pragma solidity ^0.8.0;

        contract NoEvents {
          uint256 public value;

          function setValue(uint256 _value) public {
            value = _value;
          }
        }
      `;

      const { contractAddress, abi } = await compileAndDeploySolidity(
        null,
        code,
        "user1"
      );
      await callSolidityFunction(contractAddress, "setValue", abi, "user1", [
        100,
      ]);

      const events = await getEventsFromContract(contractAddress, abi);

      expect(events).toEqual([]);
    });
  });

  describe("OpenZeppelin imports", () => {
    test("should deploy ERC20 contract using OpenZeppelin", async () => {
      const code = `
        // SPDX-License-Identifier: MIT
        pragma solidity ^0.8.20;

        import "@openzeppelin/contracts/token/ERC20/ERC20.sol";

        contract MyToken is ERC20 {
          constructor() ERC20("MyToken", "MTK") {
            _mint(msg.sender, 1000000 * 10 ** decimals());
          }
        }
      `;

      const { contractAddress, abi } = await compileAndDeploySolidity(
        null,
        code,
        "user1"
      );

      expect(contractAddress).toMatch(/^0x[a-fA-F0-9]{40}$/);

      const name = await callSolidityFunction(
        contractAddress,
        "name",
        abi,
        "user1"
      );
      expect(name).toBe("MyToken");

      const symbol = await callSolidityFunction(
        contractAddress,
        "symbol",
        abi,
        "user1"
      );
      expect(symbol).toBe("MTK");

      // Verify initial supply was minted to deployer
      const totalSupply = await callSolidityFunction(
        contractAddress,
        "totalSupply",
        abi,
        "user1"
      );
      expect(totalSupply).toBe("1000000000000000000000000"); // 1M tokens with 18 decimals
    });

    test("should deploy ERC721 contract using OpenZeppelin", async () => {
      const code = `
        // SPDX-License-Identifier: MIT
        pragma solidity ^0.8.20;

        import "@openzeppelin/contracts/token/ERC721/ERC721.sol";

        contract MyNFT is ERC721 {
          uint256 private _tokenIdCounter;

          constructor() ERC721("MyNFT", "MNFT") {}

          function mint(address to) public returns (uint256) {
            uint256 tokenId = _tokenIdCounter;
            _tokenIdCounter++;
            _safeMint(to, tokenId);
            return tokenId;
          }
        }
      `;

      const { contractAddress, abi } = await compileAndDeploySolidity(
        null,
        code,
        "user1"
      );

      expect(contractAddress).toMatch(/^0x[a-fA-F0-9]{40}$/);

      const name = await callSolidityFunction(
        contractAddress,
        "name",
        abi,
        "user1"
      );
      expect(name).toBe("MyNFT");

      const symbol = await callSolidityFunction(
        contractAddress,
        "symbol",
        abi,
        "user1"
      );
      expect(symbol).toBe("MNFT");
    });

    test("should deploy Ownable contract using OpenZeppelin", async () => {
      const code = `
        // SPDX-License-Identifier: MIT
        pragma solidity ^0.8.20;

        import "@openzeppelin/contracts/access/Ownable.sol";

        contract MyOwnable is Ownable {
          constructor() Ownable(msg.sender) {}
        }
      `;

      const { contractAddress, abi } = await compileAndDeploySolidity(
        null,
        code,
        "user1"
      );

      expect(contractAddress).toMatch(/^0x[a-fA-F0-9]{40}$/);

      // Verify owner is set correctly
      const owner = await callSolidityFunction(
        contractAddress,
        "owner",
        abi,
        "user1"
      );
      expect(owner).toMatch(/^0x[a-fA-F0-9]{40}$/);
    });
  });

  describe("integration: ERC20-like token", () => {
    test("should deploy and interact with a simple token contract", async () => {
      const code = `
        // SPDX-License-Identifier: MIT
        pragma solidity ^0.8.0;

        contract SimpleToken {
          string public name = "Test Token";
          string public symbol = "TST";
          uint8 public decimals = 18;
          uint256 public totalSupply;

          mapping(address => uint256) public balanceOf;

          event Transfer(address indexed from, address indexed to, uint256 value);

          constructor() {
            totalSupply = 1000000 * 10 ** 18;
            balanceOf[msg.sender] = totalSupply;
          }

          function transfer(address to, uint256 amount) public returns (bool) {
            require(balanceOf[msg.sender] >= amount, "Insufficient balance");
            balanceOf[msg.sender] -= amount;
            balanceOf[to] += amount;
            emit Transfer(msg.sender, to, amount);
            return true;
          }
        }
      `;

      // Deploy as user1
      const { contractAddress, abi } = await compileAndDeploySolidity(
        null,
        code,
        "user1"
      );

      // Verify name
      const name = await callSolidityFunction(
        contractAddress,
        "name",
        abi,
        "user1"
      );
      expect(name).toBe("Test Token");

      // Verify symbol
      const symbol = await callSolidityFunction(
        contractAddress,
        "symbol",
        abi,
        "user1"
      );
      expect(symbol).toBe("TST");

      // Verify total supply
      const totalSupply = await callSolidityFunction(
        contractAddress,
        "totalSupply",
        abi,
        "user1"
      );
      expect(totalSupply).toBe("1000000000000000000000000");

      // Get user2's address by calling a helper
      const helperCode = `
        // SPDX-License-Identifier: MIT
        pragma solidity ^0.8.0;
        contract Helper {
          function getAddress() public view returns (address) {
            return msg.sender;
          }
        }
      `;
      const helper = await compileAndDeploySolidity(null, helperCode, "user2");
      const user2Address = await callSolidityFunction(
        helper.contractAddress,
        "getAddress",
        helper.abi,
        "user2"
      );

      // Transfer tokens from user1 to user2
      const transferAmount = "100000000000000000000"; // 100 tokens
      await callSolidityFunction(contractAddress, "transfer", abi, "user1", [
        user2Address,
        transferAmount,
      ]);

      // Check user2's balance
      const user2Balance = await callSolidityFunction(
        contractAddress,
        "balanceOf",
        abi,
        "user1",
        [user2Address]
      );
      expect(user2Balance).toBe(transferAmount);

      // Check Transfer event
      const events = await getEventsFromContract(
        contractAddress,
        abi,
        "Transfer"
      );
      expect(events.length).toBe(1);
      expect(events[0].args.to.toLowerCase()).toBe(user2Address.toLowerCase());
      expect(events[0].args.value).toBe(transferAmount);
    });
  });
});
