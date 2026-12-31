# Finding 2 — README Python quick example uses removed `Instance.slots`

**Location:** `README.md:632-642` (`print(instance.slots["mass"])` at line 642).

**What/why:** `Instance` has no `slots` member; `__getattr__` resolves feature names and raises
`AttributeError` otherwise. The current API is `inst.mass` / `inst["mass"]`
(`docs/clients/python/instances.md`). Copying the primary Python snippet fails at runtime.

**Run:**

```bash
python3 review/repros/docs/verify.py 2
```

**Expected failing output (current tree, exit 1):**

```text
REPRODUCED [2]: finding is present (expected failing/wrong output above)
  observed: README.md:642 uses print(instance.slots["mass"])
  observed: client/python/opensysml/instance.py defines no slots member (hasattr(Instance, 'slots') is False)
  observed: docs/clients/python/instances.md documents inst.mass / inst['mass']
```

**Extra probe:**

```bash
PYTHONPATH=client/python python3 -c "from opensysml.instance import Instance; print(hasattr(Instance, 'slots'))"
# False
```

**Fix direction:** Use `model = opensysml.load(...)`, `built = model.instantiate("Demo::Vehicle")`,
`print(built.mass)`.
