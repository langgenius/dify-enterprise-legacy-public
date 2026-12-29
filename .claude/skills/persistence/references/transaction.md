# Transaction rules

## Transactional Repository

- Always use transactional repository in `pkg/data/` to manage transactions.
- For cross-repository transactions, use WithTx2 or WithTx3 methods to manage transactions.
- Transactions are organized in usecase layer, so repositories are unaware of that.
- If you are using transaction accross different repositories, consider adding WithTx methods with more than one args, accepting multiple transactional repositories as parameters.