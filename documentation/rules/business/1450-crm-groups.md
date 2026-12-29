
**Groups of contacts** (forge 7r-3, `documentation/CRM.md` › *Built in forge 7r-3*): people are put in a CRM group only by `crm.group.add`, an app's own groups with `keptBy` and a `ref` per person; whatever writes to a group reads who, and why somebody is left out, from `crm.groupPeople`, never from `crmGroupMember`.
