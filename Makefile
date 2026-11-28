.PHONY: install projects test lint build clean

install:
	npm install

projects:
	npx nx show projects

test:
	npx nx run-many -t test

lint:
	npx nx run-many -t lint

build:
	npx nx run-many -t build

clean:
	npx nx reset
