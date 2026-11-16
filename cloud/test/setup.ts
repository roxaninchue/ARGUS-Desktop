// 0.10.0: no test reaches real DNS. Every domain has an MX unless a test swaps the resolver (setDohResolver).
import { beforeEach } from "vitest";
import { setDohResolver } from "../src/disposable";
beforeEach(() => setDohResolver(async () => ({ Status: 0, Answer: [{ type: 15, data: "10 mx.example.net." }] })));
