import {
  Instance,
  Mode,
  Value,
  parseBytes,
  type CfxValue,
} from "@nathansan/cfx";

const config = parseBytes("port = 8080\n", Mode.CONF);
const root: CfxValue = config.root;
const snapshot = root.toSnapshot();
const instance = new Instance();
const document = instance.parseSyntaxBytes("a = 1\n", Mode.CFX);
document.replaceScalar(["a"], Value.integer(2n));
document.close();
instance.close();

void root;
void snapshot;

// @ts-expect-error unknown modes are rejected through the CommonJS export condition
parseBytes("x", "YAML");
