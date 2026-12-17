# F18 · Department vocabulary, glossary and diagram (owner gate 1)

Status: design for Rajan's confirmation (owner gate 1). Nothing here changes data, access or the six-level organisation. It follows Rajan's owner policy of 2026-12-17 16:15Z, recorded in [B04_OWNER_POLICY.md](B04_OWNER_POLICY.md). All examples are synthetic: no real employee, appointment or company is named.

## Where people sit

The organisation keeps its six levels, unchanged: Group of Companies > Business Category > Business Sub-Category > Type of Business > Company > Branch/Location. People and teams are a separate layer **beside** the organisation, never a level inside it. A department is never a seventh level, never a parent or child of a company or branch, and never a scope that opens data.

Today the database keeps `department` and `designation` only as free text on each employee row (`employees`, migration 00015). F19 designs the masters and assignments that replace that text without rewriting it.

## Glossary

| Term | What it is | Defined at | What it is not |
|---|---|---|---|
| **Department** | A named function such as Accounts, Sales or Stores. One reusable definition used by every company of the group. | Group master (shared definition) | Not an organisation level, not a team of one company, not a permission or data scope |
| **Designation** | A job title such as Accountant or Store Keeper. May be general, or limited to one department. | Group master (shared definition) | Not a role, not a grade of authority, never grants approval or payment rights |
| **Team** | A department working at a place: central (group), company, branch, business or shared service. | Assignment of a department to a company, branch or business context | Not a new level; a team label in two companies never links them |
| **Employee** | A person working for the group. | Per person | Not a login account; may have none |
| **Employment** | The employee's engagement with one employer company, with start and end dates. Payroll belongs here. | Per employee, per employer company | Not a branch; ends without deleting history |
| **Department membership** | One **primary** department per employment, plus any **additional** departments, each with effective dates. | Per employment | Never grants access |
| **Company placement** | The companies the employee is authorised to work for under this employment (the employer, plus others for a shared service). | Per employment | Not data access: a placement opens nothing until a security grant does |
| **Branch assignment** | The branches where the employee works, each with a designation for that assignment and effective dates. | Per employment and branch | Not data access, never makes a branch the head office |
| **Business context** | The Type of Business the assignment serves, where it matters (for example Petroleum at Beta Fuels). | Per assignment, optional | Not a grant; the business mapping rules G1–G4 still decide entries |
| **Reporting line** | Who the employee reports to: one **primary** manager and optional **functional** managers, with effective dates. Circular reporting is refused. | Per employment | Never gives the manager access to the employee's records or work |
| **Login account** | The sign-in identity (`users`). | Per person who signs in | Not an employee record; a login without an employment is allowed (for example an outside auditor) |
| **Security role** | A named set of permissions (`roles`). | Group or company | Not a department or designation |
| **Permission** | One action on one resource: View, Create, Edit, Delete or Deactivate, Verify, Approve, Cancel or Reverse, Print, Export, View sensitive. | Inside a role | Not implied by any department, designation or manager |
| **Grant** | A security role given to a login account for an explicit company and branch scope, with dates (G1: role = what, scope = where). | Per login account | The only thing that opens software access |
| **Head office** | An optional branch of a company, marked head office by an explicit authorised choice (ORG-01). It may be admin only, business operations, or both. | Per company | Never compulsory, never the first branch by default |

## Rules

1. Department and Designation are group-level masters, independent of Company, Branch, Business Type and Financial Year. Their definitions stay separate from assignments.
2. Each employment has exactly one primary department at a time; additional departments, company placements and branch assignments may be several, each with start and end dates.
3. Teams may be central (group), company, branch, business or shared service. A shared service team serves only the companies it is authorised for.
4. Department, Designation, Reporting Manager, Employee, Login Account, Security Role and Permission stay separate. No one of them is derived from another.
5. A department, designation, placement, assignment or reporting line never grants software access or financial authority. Access comes only from a grant with an explicit scope, and the operational scope rules still apply.
6. Reporting has one primary manager and optional functional managers; a chain that leads back to the employee is refused.
7. History is kept: a transfer, promotion, department change or exit ends the old record on a date and starts a new one; nothing is overwritten.
8. Head office stays optional. A company may have none.
9. No seventh level: departments and teams never sit between or below the six levels.

## Diagram

```mermaid
flowchart LR
  subgraph ORG["Organisation: six levels, unchanged"]
    G[Group] --> C1[Category] --> S1[Sub-Category] --> T1[Type of Business]
    T1 -. many to many .- CO[Company]
    G --> CO --> BR[Branch / Location<br/>head office optional]
  end
  subgraph MASTERS["Group masters"]
    D[Department]
    DS[Designation]
  end
  subgraph PEOPLE["People layer, beside the organisation"]
    E[Employee] --> EM[Employment<br/>employer company, dates]
    EM --> DM[Department membership<br/>1 primary + additional, dates]
    EM --> CP[Company placement<br/>dates]
    EM --> BA[Branch assignment<br/>designation, business context, dates]
    EM --> RL[Reporting line<br/>primary + functional, no cycles]
  end
  subgraph ACCESS["Access, separate"]
    U[Login account] --> GR[Grant: role + explicit company/branch scope + dates]
    R[Security role] --> P[Permissions]
    GR --> R
  end
  DM --> D
  BA --> DS
  EM -. employer .-> CO
  CP -. company .-> CO
  BA -. branch .-> BR
  BA -. business .-> T1
  E -. may have .-> U
  DM -. grants nothing .-x GR
  RL -. grants nothing .-x GR
```

## Synthetic examples

Synthetic Group with two companies of the same group: **Alpha Traders** (Trading, Fertilizer) with an admin-only head office, and **Beta Fuels** (Petroleum) with no head office.

| Case | What is recorded | What it does not do |
|---|---|---|
| Same department label in two firms | One Department master, Accounts. Alpha's accounts team and Beta's accounts team are two teams (Accounts at Alpha; Accounts at Beta) | An Alpha accountant sees nothing of Beta; the shared label links no data |
| Central team | Group Finance: Department Accounts, central team, employer Alpha Traders, company placements Alpha and Beta as a shared service | The placement opens nothing; the team member needs a grant for each company to work there |
| Branch team | Stores team at Beta Fuels Ranchi: Department Stores, branch assignment Ranchi, business context Petroleum, designation Store Keeper | No access to Beta's other branches or to cost figures without a grant |
| Transfer | Employee 3 (synthetic): Sales at Alpha Daltonganj until 2027-03-31; from 2027-04-01 Sales at Beta Ranchi under a new employment with Beta | Alpha history stays attributed to Alpha; the transfer triggers an access review (F20) and changes no grant by itself |
| Admin-only head office | Alpha Traders' head office hosts Accounts and Administration teams only; it is not mapped to a business type (G2 allows an admin-only HO to stay unmapped) | No business entries there under enforcement; Beta Fuels is valid with no head office at all |
| Reporting line | Employee 3 reports to a Beta Ranchi branch manager (primary) and functionally to Group Finance for cash handling | Neither manager gets access to Employee 3's records or work through the line |

## Recommendations for the gate

1. Group administration owns the Department and Designation masters; companies use them and cannot edit the shared definitions (data steward per F20).
2. Every employment names one employer company. Central and shared service staff are employed by one company and placed in the others they serve, so payroll stays with one legal employer.
3. Designations are general by default; a designation may be limited to one department where the group wants that (for example Store Keeper only in Stores).
4. Free-text department and designation on existing employees stay as they are and are matched to masters only through a review list (F19); nothing is rewritten in bulk.

## Owner gate 1

Rajan confirms this glossary, the rules, the diagram and the four recommendations, or names the changes. The confirmation is recorded in the B04 handoff with its date and place.
