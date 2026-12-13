package tools

import "testing"

// Argus_Loop.md Invariant 7: publishing asks first in Auto, and is on the floor Full access keeps.
func TestPublishingAsks(t *testing.T) {
	for _, c := range []string{
		"git push origin main", "git -C repo push", "git --no-pager push --tags",
		"npm publish", "npm --tag beta publish", "pnpm -r publish --access public", "yarn npm publish", "bun publish",
		"cargo publish", "poetry publish --build", "uv publish", "twine upload dist/*",
		"gem push argus-1.0.gem", "dotnet nuget push pkg.nupkg -s nuget.org", "nuget push pkg.nupkg",
		"mvn -B deploy", "./gradlew publish", "gradle publishToMavenCentral",
		"gh release create v1", "gh pr create --fill", "gh gist create notes.md", "gh release upload v1 app.zip",
		"gh repo create argus --public", "gh repo edit --visibility public",
		"glab release create v1", "glab mr create --fill",
		"docker push me/app", "podman push me/app", "docker buildx build -t me/app --push .",
		"wrangler pages deploy public", "npx wrangler deploy", "wrangler publish",
		"vercel", "vercel --prod", "npx vercel deploy", "netlify deploy --prod", "firebase deploy --only hosting",
		"fly deploy", "flyctl deploy", "gcloud run deploy api --source .", "gcloud app deploy",
		"shopify theme push", "aws s3 sync ./dist s3://bucket", "aws s3 cp site.zip s3://bucket/",
		"scp app.tar.gz me@server:/srv/", "rsync -avz dist/ deploy@host.example.com:/var/www",
		"cd site && npm publish", "make build; git push",
		"cd site && vercel", "npx vercel --prod", "surge ./dist", "npx surge", "docker image push me/a", "docker compose push",
		"docker-compose push", "aws --profile p s3 sync . s3://b", "rsync -av src host:dst --delete",
		"firebase hosting:channel:deploy preview",
		"sudo vercel --prod", "env X=1 vercel --prod", "X=1 vercel --prod", "time vercel --prod", "nohup vercel --prod",
		"npx -y vercel --prod", "npx --yes surge ./dist", "sudo surge .", "vercel ./site --prod", "vercel -t $T --prod",
		"rsync -av dist/ host.example.com:/x --exclude .git", "docker compose -f x.yml push",
		"docker compose --project-name x push", "./mvnw deploy", "lerna publish", "npx changeset publish",
		"./gradlew :lib:publish", "./gradlew :library:publishReleasePublicationToMavenRepository",
		"git subtree push --prefix dist origin gh-pages", "npx gh-pages -d dist", "vercel --prebuilt --token=$T",
		"vercel --token $T", "vercel --cwd app", "pnpm vercel --prod", "yarn vercel deploy", "pnpm exec vercel --prod",
		"gsutil cp site.zip gs://bucket/", "gsutil -m rsync -r dist gs://b", "gcloud storage cp a.txt gs://b",
		"serverless deploy", "npx sls deploy --stage prod", "cdk deploy", "npx cdk deploy --all", "sam deploy --guided", "aws s3 cp ./x --recursive s3://b", "gsutil cp -r dist gs://b", "mvn deploy:deploy-file -Dfile=a.jar", "yarn publish",
	} {
		if !risky(c) {
			t.Errorf("%q runs without asking in Auto", c)
		}
		if FloorReason(c) == "" {
			t.Errorf("%q isn't on the floor", c)
		}
	}
	for _, c := range []string{
		"git status", "git pull", "git stash push", "npm install", "npm install publish-tool", "pnpm run build",
		"rm -rf build", "cargo build", "mvn test", "./gradlew build", "gh pr list", "gh repo create argus --private",
		"docker build -t me/app .", "docker pull me/app", "vercel dev", "vercel env pull", "netlify status", "firebase login",
		"fly logs", "gcloud config list", "aws s3 ls s3://bucket", "aws s3 cp s3://bucket/a.txt .",
		"scp me@server:/srv/log.txt .", "rsync -av src/ backup/", `scp C:\a.txt D:\b.txt`,
		"npm i -g vercel", "echo vercel", "ls vercel", "npm install --save publish", "uv pip install publish",
		"npm run deploy-docs", "rsync -a host:/x --exclude a ./y", "echo sudo vercel-cli", "docker compose up", "gsutil cp gs://b/a.txt .", "cdk synth", "sam build", "git subtree pull --prefix x r main", "npm i gh-pages", "gsutil -m cp -r gs://b/dir .", "gsutil cp -r gs://b/dir ./out",
		"gcloud storage cp -r gs://b/d .", "gsutil rsync -r gs://b dist", "aws s3 cp --recursive s3://b/x .", "git log --format=push", "fly status", "rsync -a host:/x ./y", "scp file.txt backup/",
	} {
		if r := FloorReason(c); r != "" {
			t.Errorf("%q is on the floor: %s", c, r)
		}
	}
}
