# Contratos TypeScript congelados (P1-6, 2026-12-08)

Os testes de `core/domain` (`contract_test.go`, `catalog_test.go`)
comparavam os modelos do Go com os contratos de dados do cliente React
removido. Como o React não existe mais no repositório, as duas fontes do
contrato foram congeladas aqui, byte a byte, a partir do commit-pai
`d385070` (último commit com o React):

- `react-types-index.ts` — era `src/types/index.ts`
- `react-catalogo.ts` — era `src/services/catalogo.ts`

Estes arquivos **não são código vivo**: nada os importa, compila ou
empacota. São apenas a referência contra a qual os testes verificam que
o Go preserva o contrato de dados (campos, uniões literais e catálogo
fixo) — inclusive o formato do backup local, que ainda é lido pelo Go.
Se um dia o contrato mudar de propósito, atualize o arquivo congelado
neste diretório **e** o teste correspondente, registrando a decisão no
commit; nunca edite estes arquivos para "acompanhar" outra mudança.

Recuperação do original: `git show d385070:src/types/index.ts` e
`git show d385070:src/services/catalogo.ts`.
