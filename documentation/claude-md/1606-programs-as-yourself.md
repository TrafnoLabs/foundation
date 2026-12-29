
**Programs as yourself** (forge 77g-2, `documentation/MultiTenant.md` › *Changed in forge 77g-2*): a feature that searches a person's Volumes or Chronicles for a connected program asks `programs.Deps.MaySearch` at every call; keep a principal for later only as `Principal.Ref()`, which holds a program to its tenant (`WithinTenant`), and read a person's grants only through `Policy.userGrants`.
