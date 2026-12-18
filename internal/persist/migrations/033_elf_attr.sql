-- +goose Up

-- 妖精屬性（Java: characters.ElfAttr）：0=無、1=地、2=火、4=水、8=風
ALTER TABLE characters
    ADD COLUMN IF NOT EXISTS elf_attr SMALLINT NOT NULL DEFAULT 0;

-- +goose Down

ALTER TABLE characters
    DROP COLUMN IF EXISTS elf_attr;
