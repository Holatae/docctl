FROM fedora:44
LABEL authors="victor"

# Byggverktyg och externa beroenden för hela pipelinen:
#  - typst + pandoc: Markdown → PDF/HTML/DOCX
#  - libreoffice-writer: FODT-källor (annars hoppas FODT-testerna över)
#  - git: används av `docctl init`
#  - gnupg: inte nödvändigt för signering (sker i Go), men användbart för
#    interop-kontroller med `gpg --verify`
RUN dnf copr enable claaj/typst -y

RUN dnf5 update -y && dnf5 install -y \
        gnupg git pandoc go typst libreoffice-writer \
    && dnf5 clean all

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .

CMD ["go", "test", "./...", "-v"]
