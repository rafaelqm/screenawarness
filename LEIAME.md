# Tempo de Tela

Conta o tempo de uso dos apps no Windows, mostra um aviso quando o limite passa (sem fechar nem travar nada) e envia o relatório para um painel dos pais.

| Pasta ou arquivo | O que é |
|---|---|
| `TempoDeTela-Instalador.exe` | Instalador para o Windows 11 (64 bits), gerado por `app/compilar.sh` |
| `painel/publico/index.html` | Painel dos pais, um arquivo só |
| `painel/publico/instalador.exe` e `.zip` | Cópias do instalador que o painel oferece para baixar |
| `banco/supabase.sql` | Tabelas, permissões e funções do Supabase |
| `app/` | Código do programa (Go) |

## 1. Preparar o Supabase (uma vez)

1. Crie um projeto em supabase.com. O plano gratuito serve.
2. Em **SQL Editor**, cole o conteúdo de `banco/supabase.sql` e clique em **Run**.
3. Em **Authentication > Users**, clique em **Add user**, crie seu usuário com e-mail e senha e deixe o e-mail confirmado automaticamente.
4. Em **Authentication > Sign In / Providers**, desligue o cadastro de novos usuários. Só você precisa entrar.
5. Em **Settings > API Keys**, copie a chave publicável (`sb_publishable_…`). O endereço do projeto é `https://<código>.supabase.co`. Nunca use a chave secreta (`sb_secret_…`) no programa ou no painel.

## 2. Abrir o painel

Abra `painel/publico/index.html` no navegador, entre com seu usuário. Em **Adicionar computador**, dê um nome e clique em **Gerar código**.

### Publicar na Vercel

1. O painel já aponta para o projeto `tempo-de-tela` do Supabase (`SERVIDOR` em `painel/fonte.html`). Se trocar de projeto, mude ali e rode `sh painel/montar.sh`.
2. Em um terminal, entre na pasta `painel` e rode `npx vercel deploy --prod`. Na primeira vez ele pede o login e o nome do projeto. A pasta já traz a configuração (`vercel.json`).

O endereço da Vercel é público, mas sem o seu login ninguém vê dados: quem barra é o banco.

## 3. Instalar no computador do filho

1. Entre no Windows **com a conta do seu filho**.
2. Baixe `https://screenawarness.vercel.app/instalador.exe` (ou `instalador.zip`, com instruções) e execute. Não precisa entrar no painel nesse computador. O Windows pede a senha de um administrador.
3. No fim, deixe marcado **Abrir e configurar agora**. Crie o PIN dos pais, digite o código do painel e clique em **Conectar**.

O instalador não tem assinatura digital, então o SmartScreen pode mostrar "O Windows protegeu o computador": clique em **Mais informações > Executar assim mesmo**. Se o Controle Inteligente de Aplicativos estiver ligado, ele pode bloquear o programa sem dar essa opção, e não há como liberar um app só: é preciso desligá-lo em Segurança do Windows > Controle de aplicativos e do navegador.

A conta do seu filho deve ser do tipo **padrão**, não administrador. Um administrador pode desinstalar o programa.

Se o `servidor.json` baixado do painel estiver na mesma pasta do instalador, o código já vem preenchido. O servidor padrão do app fica em `app/servidor-padrao.json`.

## Como a contagem funciona

- Conta o app que está em primeiro plano. Música tocando atrás do jogo não conta.
- Para depois de 5 minutos sem teclado, mouse ou controle de Xbox. Em tela cheia, espera 30 minutos, por causa de vídeos e outros controles.
- Não conta tela bloqueada nem computador dormindo.
- Reconhece jogos de Steam, Epic, Xbox, Riot, EA, Ubisoft, GOG e Rockstar pela pasta, além de Roblox, Minecraft e outros pelo nome. Se um jogo escapar, mude o tipo dele em **Limites e apps**. O que já foi contado muda junto.
- Jogo dentro do navegador conta como navegador.
- Avisa 10 minutos antes do limite, no limite e a cada 15 minutos de uso depois dele. Tudo isso é ajustável.
- Sem internet, continua contando e envia depois. Guarda 60 dias no computador.

Não registra teclas, telas, sites nem títulos de janelas. O ícone fica visível perto do relógio, e seu filho pode ver o próprio relatório.

## Limitações

- Jogos em tela cheia exclusiva podem encobrir o aviso. O som toca assim mesmo. "Janela sem borda" nas opções do jogo resolve.
- Se o programa for encerrado pelo Gerenciador de Tarefas, o Windows o abre de novo em até 5 minutos.
- Quem apagar a pasta `%LOCALAPPDATA%\TempoDeTela` desconecta o computador. O painel passa a mostrar há quanto tempo ele não aparece.
- Projetos gratuitos do Supabase são pausados depois de cerca de 7 dias com pouca atividade, por exemplo nas férias. Os dados ficam guardados e o projeto é reativado no site deles.

## Compilar

`sh app/compilar.sh` testa e gera o instalador e o painel. Precisa de Go, Python 3 e NSIS.
